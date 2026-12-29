# agent-platform

A small, self-hosted platform for running AI agents, built in milestones.

The first milestone is an LLM gateway: LiteLLM Proxy backed by Postgres, giving
each app a virtual key with a model allowlist, a budget and provider failover.

**Status:** in progress. The gateway runs; the key CLI and smoke tests are next.

## Run it

Needs Docker with Compose, and API keys for Anthropic and OpenAI.

```bash
cp .env.example .env   # then fill in the values
make up
```

The gateway listens on `127.0.0.1:4000`. Set `GATEWAY_PORT` in `.env` to change it.

See [why this uses a gateway](docs/decisions/0001-use-an-llm-gateway.md).

## License

[Apache-2.0](LICENSE)
