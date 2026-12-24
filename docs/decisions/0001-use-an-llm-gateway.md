# 1. Call models through a gateway, not providers directly

- Status: accepted
- Date: 2026-12-24

## Context

An app that calls a provider's SDK directly holds that provider's real API key,
names a specific model in its code, and stops working when the provider is down.
Each new app repeats the same key handling, retry logic and cost tracking.

## Decision

Apps call a self-hosted LiteLLM Proxy. It holds the provider keys and gives each
app a virtual key with its own model allowlist and budget. Apps ask for a
purpose, such as `scoring`, and the gateway decides which model serves it.

## Consequences

Gains:

- Provider keys live in one place. A leaked virtual key is capped and revocable.
- Models can be changed, and failover added, without touching app code.
- Spend is recorded per app and limited before a request reaches the provider.

Costs:

- The gateway is a new single point of failure, and it adds a network hop.
- It depends on Postgres for keys, budgets and spend.
- Failover across providers is not transparent. Requests are translated between
  API formats, some parameters are dropped, and a different model can give a
  different answer to the same prompt.
- Cost figures come from LiteLLM's price list, so they are estimates. The
  provider's invoice is authoritative.

## Alternatives

- **Direct SDK calls:** simplest, and right for one app with one provider. It
  has no shared budgets or failover.
- **A shared client library:** avoids the extra hop, but every app still holds
  provider keys, and each language needs its own version.
