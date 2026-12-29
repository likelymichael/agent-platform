# agent-platform

A small, self-hosted platform for running AI agents, built in milestones.

The first milestone is an LLM gateway: LiteLLM Proxy backed by Postgres, giving
each app a virtual key with a model allowlist, a budget and provider failover.

**Status:** in progress. The gateway and key CLI work; smoke tests are next.

## Run it

Needs Docker with Compose, and API keys for Anthropic and OpenAI.

```bash
cp .env.example .env   # then fill in the values
make up
```

The gateway listens on `127.0.0.1:4000`. Set `GATEWAY_PORT` in `.env` to change it.

## Give an app a key

`agentctl` needs Go to build and the admin key from `.env` to run.

```bash
make build
set -a; . ./.env; set +a
./bin/agentctl key create --name job-pipeline --models scoring,drafting --budget 5 --period 1d
./bin/agentctl spend --key-name job-pipeline
```

The key is saved to `.keys/job-pipeline`, which is gitignored, and is never
printed. Spend can take about 10 seconds to appear after a request.

See [why this uses a gateway](docs/decisions/0001-use-an-llm-gateway.md).

## License

[Apache-2.0](LICENSE)
