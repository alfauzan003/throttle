# Throttle Architecture

This repository is currently implementing the limiter-first slice of Throttle.

## Components in place

- `cmd/limiter` - single Go binary serving the limiter API
- Redis - source of truth for quota state and reservations
- YAML rule config - loaded from `config/rules.yaml`

## Request flow

1. Caller sends `POST /v1/check`.
2. The limiter loads the configured rule and dispatches to the matching algorithm.
3. The algorithm executes a Lua script atomically in Redis.
4. For token-bucket rules, successful checks create a reservation record in Redis.
5. Caller later sends `POST /v1/reconcile` with the real cost.
6. The limiter consumes the reservation and adjusts the bucket by `actual - reserved`.
7. `GET /v1/quota/:key` reports the current remaining capacity for each active rule.

## Concurrency model

All quota mutations happen inside Redis Lua scripts. That keeps read-modify-write atomic without application-level locks and is the key correctness property for concurrent checks.

## Runtime config

- Rule definitions live in `config/rules.yaml`
- `fsnotify` watches the config file's directory for changes
- Successful reloads swap the active config and algorithm registry atomically
- Invalid reloads keep the last good config active and are surfaced through metrics/logging

## Current implementation boundary

The gateway, Postgres schema, OAuth flow, provider adapters, dashboard, and production deploy stack are still defined only in the plan docs. They have not been implemented in this session.
