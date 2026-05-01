# Throttle

Self-hosted, multi-provider AI gateway with a standalone rate-limit service in front of it.

> Status: limiter complete and hardened. Gateway implementation is next. See the [design spec](docs/superpowers/specs/2026-05-01-throttle-design.md).

## Components

- `limiter` - standalone HTTP rate-limit service
- `gateway` - OpenAI-compatible LLM gateway
- `dashboard` - React SPA

## Current focus

The limiter service is implemented in this repo today. The next implementation pass is the gateway plan described in:

- [Limiter plan](docs/superpowers/plans/2026-05-01-throttle-limiter.md)
- [Gateway plan](docs/superpowers/plans/2026-05-01-throttle-gateway.md)
- [Dashboard + deploy plan](docs/superpowers/plans/2026-05-01-throttle-dashboard-deploy.md)

## Quick start

```bash
docker compose -f deploy/docker-compose.dev.yml up --build

curl -s http://localhost:8081/healthz

curl -s -X POST http://localhost:8081/v1/check \
  -H 'content-type: application/json' \
  -d '{"key":"demo","rule":"llm_spend_per_minute","cost":0.01}'
```

## Architecture

- `cmd/limiter` exposes `/v1/check`, `/v1/reconcile`, `/v1/quota/:key`, `/healthz`, and `/metrics`
- Redis is the source of truth for quota state and reservation records
- Token bucket, fixed window, and sliding window logic run atomically through embedded Lua scripts
- YAML rules hot-reload from `config/rules.yaml`, and invalid reloads keep the last good config active

## Benchmarks

See [loadtest/README.md](loadtest/README.md) and [loadtest/k6_limiter.js](loadtest/k6_limiter.js).
