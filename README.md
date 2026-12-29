# agent-platform

A small, self-hosted platform for running AI agents, built in milestones.

The first milestone is an LLM gateway: [LiteLLM Proxy](https://docs.litellm.ai/)
backed by Postgres. Each app gets a virtual key with a model allowlist and a
budget, and requests fail over from Claude to OpenAI when Claude is unavailable.

```mermaid
flowchart LR
    app["App<br/>(virtual key)"] -->|"/v1/messages<br/>model: scoring"| gw
    ctl["agentctl<br/>(admin key)"] -->|create keys, read spend| gw
    subgraph compose["Docker Compose on 127.0.0.1"]
        gw["LiteLLM Proxy<br/>allowlist, budget, routing"] <-->|keys, budgets, spend| db[(Postgres)]
    end
    gw -->|"1st choice"| claude["Anthropic"]
    gw -.->|"if Claude fails"| openai["OpenAI"]
```

Apps ask for a purpose, not a provider's model. The aliases are defined in
[`gateway/config.yaml`](gateway/config.yaml):

| Alias | First choice | Fallback |
|---|---|---|
| `scoring` | `claude-haiku-5-5` | `gpt-6-luna` |
| `drafting` | `claude-sonnet-5-5` | `gpt-6-luna` |

See [why this uses a gateway](docs/decisions/0001-use-an-llm-gateway.md).

## Run it

Needs Docker with Compose, Go, and API keys for Anthropic and OpenAI.

```bash
cp .env.example .env   # then fill in the values
make up                # start and wait until healthy
make smoke             # check it with real requests, for a fraction of a cent
```

The gateway listens on `127.0.0.1:4000`. Set `GATEWAY_PORT` in `.env` to change
it. `make down` stops everything and keeps the data.

## Give an app a key

```bash
make build
set -a; . ./.env; set +a
./bin/agentctl key create --name job-pipeline --models scoring,drafting --budget 5 --period 1d
./bin/agentctl spend --key-name job-pipeline
```

The key is saved to `.keys/job-pipeline`, which is gitignored, and is never
printed. Spend can take about 10 seconds to appear after a request.

Apps that use the Anthropic SDK need no new client. Set `ANTHROPIC_BASE_URL` to
the gateway, `ANTHROPIC_API_KEY` to the virtual key, and use an alias as the
model. Turn off the SDK's own retries, because the gateway already retries and
the two multiply. The `x-litellm-model-name` response header names the model that
answered.

## Smoke tests

`make smoke` makes real requests and checks that:

- a normal request succeeds and its cost is recorded
- a request goes to OpenAI when Claude is unreachable, using a temporary second
  gateway whose Claude address refuses connections
- a key that has used up its budget is rejected
- a key asking for a model outside its allowlist is rejected
- a sample job-scoring app works through the gateway

The last check needs that app, which lives in a separate repo. It is reported as
skipped if the app isn't at `../job-pipeline` or `JOB_PIPELINE_DIR`.

## Known limitations

- **Local use only.** One gateway and one database, with no TLS or redundancy.
  Running several gateways would also need Redis, to share budget counters, rate
  limits and cooldowns.
- **Failover changes the model.** Requests are translated to OpenAI's API,
  unsupported parameters are silently dropped, and answers can differ. The
  `drafting` fallback is a cheaper tier than its first choice.
- **The fallback can run out.** Both aliases share one OpenAI account's limits,
  which can be low on a free plan.
- **`gpt-6-luna` spends output tokens on hidden reasoning.** Leave room in
  `max_tokens` (about 4,000 for a one-page draft) or a fallback answer may be cut
  off.
- **A hanging provider is slow to fail over.** Claude gets two attempts first,
  each up to 60 seconds for `scoring` and 180 for `drafting`.
- **Budgets use estimates.** Costs come from LiteLLM's price list, not your
  invoice. A request is refused if its worst case doesn't fit the remaining
  budget, even if its real cost would have.
- **Budget resets follow the calendar.** `1d` resets at midnight UTC, and can
  take about 10 minutes to apply.
- **`agentctl` only creates keys and reads spend.** It can't revoke or rotate
  keys, and doesn't check that model names exist.
- **Not tested:** streaming, `drafting` failover, and failover caused by timeouts
  or rate limits rather than refused connections.

## License

[Apache-2.0](LICENSE)
