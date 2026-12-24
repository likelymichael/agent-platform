# agent-platform

A small, self-hosted platform for running AI agents, built in milestones.

The first milestone is an LLM gateway: LiteLLM Proxy backed by Postgres, giving
each app a virtual key with a model allowlist, a budget and provider failover.

**Status:** in progress. The gateway is not runnable yet.

See [why this uses a gateway](docs/decisions/0001-use-an-llm-gateway.md).

## License

[Apache-2.0](LICENSE)
