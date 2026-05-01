# Throttle — Design Specification

**Status:** Approved (brainstorming complete)
**Date:** 2026-05-01
**Author:** habibalfauzan1@gmail.com

## 1. What it is

Throttle is a self-hosted, multi-provider AI gateway with a standalone HTTP rate-limit service in front of it. Two Go binaries, one repo, one deployable stack on a single VPS via docker-compose. The rate limiter is the architectural showpiece; the gateway is the real-world API that demonstrates why the limiter matters.

The headline pitch: a sub-millisecond, dollar-cost rate limiter with two-phase pre-flight reservation and post-flight reconciliation, fronting an OpenAI-compatible LLM gateway that speaks to Groq, Gemini, and Together AI.

License: unlicensed (all rights reserved).

## 2. Goals

- Demonstrate senior backend skills: algorithm choice, atomic concurrency in Redis Lua, distributed-systems thinking, latency engineering, observability, operational thinking (fail-open vs fail-closed).
- Ship in 5–6 weeks at ~2 hrs/day.
- Be live, demoable, and curlable from a published URL.
- Have a README and benchmarks that do the heavy lifting on a portfolio.

## 3. Non-goals

- Not a billing system. Cost accounting is monotonic enough for quota enforcement, not invoice-grade.
- Not a multi-tenant SaaS. No team accounts, no admin panel, no paid tiers.
- Not a replacement for OpenAI/Anthropic. Demo uses free-tier providers only.
- Not Kubernetes-shaped. Single VPS, docker-compose. No k8s, no Helm, no Terraform, no service mesh, no message queue.

## 4. Stack

- **Language:** Go (monoglot — chosen over Java/Spring Boot and over Go+Spring Boot polyglot for shipping discipline).
- **Storage:** Redis (quota state, source of truth) + Postgres (users, keys, audit log).
- **Dashboard:** React + Vite + Tailwind + TanStack Query + Recharts.
- **Auth:** GitHub OAuth for dashboard; API keys (`ai_live_<26 random chars>`) for gateway.
- **Providers:** Groq (free tier), Gemini (free tier), Together AI (free credits). All free-tier; no paid API keys needed for the live demo. OpenAI and Anthropic adapters are documented as future work, not built.
- **Deployment:** docker-compose on user's existing VPS, fronted by Caddy.
- **Demo shape:** read-only public dashboard with anonymized aggregate metrics; private API keys handed out by the maintainer.

## 5. System architecture

Two Go services + a static React dashboard + two stateful stores. All on one VPS, all in docker-compose, all on the same docker network.

```
                  Internet
                     │
                     ▼
              ┌──────────────┐
              │    Caddy     │  TLS, routing
              └──────┬───────┘
                     │
          ┌──────────┼──────────────┐
          ▼          ▼              ▼
    ┌─────────┐ ┌─────────┐  ┌────────────┐
    │ gateway │ │dashboard│  │  limiter   │
    │  :8080  │ │  :3000  │  │   :8081    │
    └────┬────┘ └────┬────┘  └─────┬──────┘
         │           │             │
         │   ┌───────┘             │
         │   │   ┌─────────────────┘
         ▼   ▼   ▼
       ┌─────────────┐    ┌──────────┐
       │  Postgres   │    │  Redis   │
       │ users, keys,│    │ counters │
       │ usage_log   │    │ buckets  │
       └─────────────┘    └──────────┘

    Gateway → upstream providers:
    Groq | Gemini | Together AI
```

### 5.1 Services

- **limiter** (port 8081): standalone rate-limit service. Endpoints: `POST /v1/check`, `POST /v1/reconcile`, `GET /v1/quota/:key`, `GET /healthz`, `GET /metrics`. Talks only to Redis. YAML rule config, hot-reloadable.
- **gateway** (port 8080): OpenAI-compatible LLM gateway. Endpoint: `POST /v1/chat/completions` (streaming + non-streaming), `GET /v1/models`, `GET /healthz`, `GET /metrics`. Calls limiter HTTP pre-flight (estimated cost USD), proxies to upstream provider, calls limiter HTTP post-flight (true cost USD), writes to `usage_log` async. Owns OAuth, sessions, and API key management.
- **dashboard** (port 3000): static React SPA. Calls gateway endpoints under `/api/`. Single-origin via Caddy.

### 5.2 Single-request data flow

1. Client → gateway with API key + chat completion request.
2. Gateway authenticates the key (Postgres lookup, in-memory LRU cache, 5-min TTL).
3. Gateway computes estimated cost: `input_tokens × input_price + max_tokens × output_price`.
4. Gateway → limiter `POST /v1/check` with key + estimated cost. Limiter atomically reserves (Lua) and returns `{allowed, remaining, reset_at, reservation_id}`.
5. If denied → gateway returns 429 + `Retry-After`. Logs `status=denied` to `usage_log`. Done.
6. If allowed → gateway proxies to upstream provider (streaming or buffered).
7. Gateway computes actual cost from real token usage in the response.
8. Gateway → limiter `POST /v1/reconcile` with `{reservation_id, actual_cost}`. Delta = actual − estimated; can be negative (refund) or positive (over-debit).
9. Gateway writes `usage_log` row to Postgres async (non-blocking).
10. Response returned to client.

The pre-flight/post-flight reconciliation is the architectural centerpiece. It is what makes a cost-based (not request-based) rate limiter work in production where cost is unknown until after the upstream call.

## 6. The limiter service

### 6.1 API

```
POST /v1/check       { key, rule, cost }    → { allowed, remaining, reset_at, reservation_id }
POST /v1/reconcile   { reservation_id, actual_cost } → { ok }
GET  /v1/quota/:key                         → { rules: [{name, remaining, reset_at}] }
GET  /healthz                               → { ok, rule_version }
GET  /metrics                               → Prometheus exposition
```

### 6.2 Algorithms

| Algorithm | Used for | Rationale |
|---|---|---|
| Token bucket | Per-key dollar quotas (LLM calls) | Bursts up to capacity; smooth refill; supports float costs |
| Fixed window | Signup endpoint, key issuance | Simplest; cheap; fine for low-frequency abuse vectors |
| Sliding window log | "Top-key" anomaly detection on dashboard | Accurate at small windows |

All three implemented as Lua scripts under `internal/limiter/lua/` and embedded via `//go:embed`. README contains a tradeoff matrix defending the choice.

### 6.3 Atomic Lua

Every check runs as a single `EVAL` against Redis:

- Read current bucket state.
- Compute refill since last call (token bucket only).
- Subtract cost.
- Write back.
- Return decision + reservation_id.

All atomic in Redis. No locks. No race. This is the senior signal.

### 6.4 Reservation & reconciliation

`POST /v1/check` writes `reservation:{id} → {key, rule, reserved_cost}` with a configurable per-rule TTL (default 60s; LLM-spend rules use 5 min to cover long completions). Returns the UUID `reservation_id`.

`POST /v1/reconcile` looks up the reservation, computes `delta = actual − reserved`, and atomically adjusts the bucket (Lua again). Idempotent: if the reservation is gone (TTL expired), it no-ops and logs a warning. If `delta > 0`, the bucket may go briefly negative — this is correct, since the caller has already received the response, and we are recording overuse rather than denying it. README documents this explicitly.

### 6.5 Rule configuration

YAML, hot-reloaded via `fsnotify`:

```yaml
rules:
  llm_spend_daily:
    algorithm: token_bucket
    capacity: 1.00          # 1 USD/day
    refill_per_second: 0.0000115740
    reservation_ttl_seconds: 300
    on_redis_error: fail_closed
  llm_spend_per_minute:
    algorithm: token_bucket
    capacity: 0.05
    refill_per_second: 0.000833
    reservation_ttl_seconds: 300
    on_redis_error: fail_closed
  signup_per_ip:
    algorithm: fixed_window
    window_seconds: 3600
    max: 5
    on_redis_error: fail_open
  key_issuance_per_user:
    algorithm: fixed_window
    window_seconds: 86400
    max: 10
    on_redis_error: fail_open
```

`/healthz` returns `rule_version` so reload success can be verified.

### 6.6 Failure modes

`on_redis_error` is per-rule and required:

- `fail_closed`: deny on Redis error. Used for spend-protection rules.
- `fail_open`: allow on Redis error. Used for low-stakes anti-abuse rules.

README documents this as a tradeoff, not a best practice.

### 6.7 Observability

- Prometheus: `limiter_check_duration_seconds` (histogram), `limiter_check_total{rule, decision}`, `limiter_redis_errors_total`, `limiter_reservations_active`.
- Structured JSON logs (zerolog).
- OpenTelemetry traces, propagated from gateway via headers.

The README's headline numbers (p50, p99, throughput) come from these metrics.

## 7. The gateway service

### 7.1 API

```
POST /v1/chat/completions     OpenAI-compatible, streaming + non-streaming
GET  /v1/models               lists models across all providers
GET  /healthz
GET  /metrics
```

Plus auth/session endpoints under `/api/` for the dashboard:

```
GET  /api/auth/github          OAuth start
GET  /api/auth/github/callback OAuth callback
POST /api/auth/logout
GET  /api/me                   current user
GET  /api/keys                 list user's keys
POST /api/keys                 create (returns full key once)
DELETE /api/keys/:id           revoke
GET  /api/usage                user's usage time-series
GET  /api/quotas               user's quota state (proxies limiter /v1/quota/:key per key)
GET  /api/public/metrics       anonymized aggregates for public dashboard
```

No `/embeddings`, no `/images`, no `/audio` on `/v1`. Scope discipline.

### 7.2 OpenAI compatibility

Any OpenAI-shaped client works with one config change:

```python
client = OpenAI(api_key="ai_live_xxx", base_url="https://throttle.example.com/v1")
client.chat.completions.create(model="groq/llama-3.3-70b", ...)
```

Model names use `<provider>/<model>` format. Explicit routing, no magic.

### 7.3 Provider abstraction

```
internal/gateway/providers/
  provider.go       # interface: Chat(ctx, req) (resp, error); ChatStream(ctx, req) (chan, error)
  groq.go           # OpenAI-compatible passthrough
  gemini.go         # OpenAI ↔ Gemini schema translation
  together.go       # OpenAI-compatible passthrough
  registry.go       # model name → adapter
  pricing.go        # YAML pricing table loader
```

Pricing in `config/pricing.yaml` (per-million tokens, input + output, per model). The README is explicit that we account in dollars even though demo traffic uses free tiers, because that is the same accounting a paid deployment would use.

### 7.4 Streaming

`stream: true` returns SSE chunks. Gateway:

- Opens SSE connection to upstream provider.
- Forwards chunks to client as they arrive (no buffering).
- Tallies tokens from the final `usage` chunk where the provider returns one (Groq, Together) or estimates from output text (Gemini).
- After stream closes, runs reconcile + usage_log write.

This path is tricky and gets its own README section.

### 7.5 Auth

API keys: `ai_live_<26 random chars>`. Stored as bcrypt hash + last-4 plaintext (for `ends in ...x9k2` UI display). Lookup is by `prefix_hash` (sha256 of first 8 chars, indexed) for speed, then bcrypt compare against the stored hash.

In-memory LRU cache of `key_hash → user_id, rule_assignments` with 5-minute TTL. Invalidated on key revocation via Postgres `LISTEN/NOTIFY`.

Hot-path auth is a memory lookup, not a DB call. Important for the latency story.

### 7.6 Failure handling

| Failure | Behavior |
|---|---|
| Upstream provider 5xx | One retry with backoff, then 502. Reconcile with `actual_cost = 0`. |
| Upstream timeout (10s default) | 504. Reconcile with `actual_cost = 0`. |
| Limiter unreachable on `/v1/check` | Per-rule `on_redis_error` config (fail_open or fail_closed). |
| Limiter unreachable on `/v1/reconcile` | Enqueue to local on-disk retry queue (BoltDB). Retry forever. Reservation TTL-expires in Redis if reconcile never lands. |

## 8. Dashboard

### 8.1 Routes

```
/                Public landing — what is this, curl example, GitHub link
/metrics         Public read-only — anonymized live metrics
/login           GitHub OAuth entry
/app             Authenticated home — your usage, your spend
/app/keys        Manage API keys
/app/usage       Per-key usage breakdown, time-series chart
/app/quotas      Rules applied to your keys, current remaining
```

### 8.2 Public `/metrics` page

Four live tiles, polled every 2s via `/api/public/metrics`:

- Requests/sec (line chart, last 5 min)
- Allow vs deny ratio (donut)
- p50 / p99 latency (two big numbers)
- Top 5 models by request count (bar)

No usernames, no key prefixes, no IPs. Aggregates only. Pulls from Prometheus via a thin gateway endpoint. This is the page recruiters land on from the resume link.

### 8.3 Auth flow

1. `/login` → GitHub OAuth redirect.
2. Callback → server verifies, upserts `users` row.
3. Server issues HTTP-only secure session cookie (signed, 30-day TTL).
4. SPA reads `/api/me` to know it is logged in.

OAuth is handled inside the gateway service. Dashboard is static; calls gateway under `/api/`. Single-origin via Caddy, no CORS.

### 8.4 API-key UX

- Create key returns the full `ai_live_xxx` exactly once with a clear "copy now, you will not see this again" warning.
- After creation, only prefix + last-4 are stored and shown.
- Revoke is instant via `LISTEN/NOTIFY` cache invalidation.
- Each key has an optional name.

### 8.5 Out of scope

No WebSocket (polling fine), no theme switcher, no settings/profile, no mobile-optimized layout beyond Tailwind defaults, no onboarding, no email notifications. All future work.

## 9. Data model (Postgres)

```sql
users (
  id              bigserial primary key,
  github_id       bigint unique not null,
  github_login    text not null,
  avatar_url      text,
  created_at      timestamptz not null default now()
)

api_keys (
  id              bigserial primary key,
  user_id         bigint not null references users(id) on delete cascade,
  name            text not null,
  key_prefix      text not null,
  key_last4       text not null,
  key_hash        text not null,
  prefix_hash     text not null,
  revoked_at      timestamptz,
  created_at      timestamptz not null default now()
)
create index on api_keys (prefix_hash) where revoked_at is null;

quota_assignments (
  id              bigserial primary key,
  user_id         bigint not null references users(id) on delete cascade,
  rule_name       text not null,
  created_at      timestamptz not null default now(),
  unique (user_id, rule_name)
)

usage_log (
  id              bigserial primary key,
  api_key_id      bigint not null references api_keys(id),
  user_id         bigint not null references users(id),
  model           text not null,
  input_tokens    integer not null,
  output_tokens   integer not null,
  cost_usd        numeric(12,8) not null,
  status          text not null,             -- 'ok' | 'denied' | 'upstream_error'
  latency_ms      integer not null,
  created_at      timestamptz not null default now()
)
create index on usage_log (user_id, created_at desc);
create index on usage_log (api_key_id, created_at desc);

schema_migrations (id text primary key, applied_at timestamptz default now())
```

Notes:

- No `quotas` table. Quota state lives in Redis (source of truth, fast). Postgres only knows which rules apply to which user via `quota_assignments`. The limiter's YAML defines what each rule means.
- `usage_log` is append-only. Aggregations run directly on it; daily rollup is future work.
- `cost_usd` is `numeric(12,8)` — float would lose precision at the per-token level.
- Migrations: plain SQL files in `migrations/`, applied via `golang-migrate`. No ORM. Queries via sqlc.
- On user signup, default `quota_assignments` rows are inserted: `llm_spend_daily` ($0.10/day demo cap), `llm_spend_per_minute`, `key_issuance_per_user`.

## 10. Project layout

```
project3/
├── cmd/
│   ├── limiter/main.go
│   ├── gateway/main.go
│   └── migrate/main.go
├── internal/
│   ├── limiter/
│   │   ├── server.go
│   │   ├── algorithms/
│   │   │   ├── token_bucket.go
│   │   │   ├── fixed_window.go
│   │   │   └── sliding_window.go
│   │   ├── lua/
│   │   │   ├── token_bucket.lua
│   │   │   ├── fixed_window.lua
│   │   │   └── sliding_window.lua
│   │   ├── rules/
│   │   └── reservation.go
│   ├── gateway/
│   │   ├── server.go
│   │   ├── auth/
│   │   ├── providers/
│   │   ├── limiter_client.go
│   │   ├── usage_writer.go
│   │   └── stream.go
│   ├── store/
│   │   ├── postgres/
│   │   └── redis/
│   └── observability/
│       ├── metrics.go
│       ├── tracing.go
│       └── logging.go
├── web/                          # React + Vite + Tailwind dashboard
├── config/
│   ├── rules.yaml
│   └── pricing.yaml
├── migrations/
│   └── 0001_init.sql
├── deploy/
│   ├── docker-compose.yml
│   ├── Caddyfile
│   ├── Dockerfile.limiter
│   ├── Dockerfile.gateway
│   └── Dockerfile.dashboard
├── loadtest/
│   ├── k6_limiter.js
│   └── k6_gateway.js
├── docs/
│   ├── architecture.md
│   ├── algorithms.md
│   ├── failure-modes.md
│   └── superpowers/specs/
├── .github/workflows/ci.yml
├── go.mod
├── README.md
├── FUTURE_WORK.md
├── CHANGELOG.md
└── Makefile
```

### 10.1 Build commands (Makefile)

```
make dev              # docker-compose up with hot-reload (air for Go, vite for dashboard)
make test             # all Go tests + race detector
make test-integration # spins up Redis + Postgres testcontainers
make loadtest         # runs k6 against local stack
make build            # builds three binaries + dashboard static assets
make lint             # golangci-lint + eslint
```

### 10.2 CI

Single GitHub Actions workflow: lint → unit tests (`-race`) → integration tests (postgres, redis services) → build all three binaries → build docker images (no push). Target: <4 min total runtime.

### 10.3 Versioning

Git tags semver (`v0.1.0`, `v0.2.0`, …). Docker images tagged `latest` and git SHA. `CHANGELOG.md` so the project looks maintained.

## 11. Testing strategy

### 11.1 Unit tests

- Algorithm tests: table-driven; empty bucket, full bucket, refill across time, cost > capacity, cost = 0, fractional cost.
- Lua scripts via `miniredis` (executes Lua faithfully, in-memory).
- Provider adapter tests: each provider's request/response translation tested with fixture JSON in `testdata/`. No live calls.
- Auth: API key generation, hashing, prefix indexing, revocation cache invalidation.

### 11.2 Integration tests

- Real Redis via `testcontainers-go`. End-to-end: HTTP `/v1/check` → Lua → Redis → response.
- Real Postgres via `testcontainers-go`. Migrations on a fresh DB per test.
- Gateway → limiter integration: both spun up, real HTTP, reconciliation asserted.

### 11.3 Race-condition test (load-bearing)

`internal/limiter/algorithms/token_bucket_race_test.go`: 1000 goroutines × 100 concurrent `/v1/check` calls against a shared bucket. Asserts `sum(allowed_cost) <= capacity` across 50 runs. The test pointed at in interviews when correctness under concurrency comes up.

### 11.4 Reconciliation correctness

- Reserve 0.05, reconcile 0.03 → bucket shows 0.02 refunded.
- Reserve 0.05, reconcile 0.08 → bucket shows 0.03 over-debited (negative balance allowed).
- Reserve, never reconcile → after TTL the reservation key expires, bucket refills naturally.

### 11.5 Load tests

`loadtest/k6_limiter.js` and `loadtest/k6_gateway.js`. Targets: 10k req/s sustained on `/v1/check`, p99 < 5ms. Results saved to `loadtest/results/<date>-<sha>.json` and linked from the README. Load tests must be run from a separate machine (not the VPS) to avoid measuring the load generator's CPU rather than the service.

### 11.6 Out of scope

E2E browser tests for the dashboard, mutation testing, property-based tests (a stretch goal for token_bucket only).

### 11.7 Coverage

Target: 80%+ on `internal/limiter/`, 70%+ on `internal/gateway/`. Reported by `go tool cover`, not enforced as a hard CI gate.

## 12. Timeline

5–6 weeks at ~2 hrs/day, more on weekends.

| Week | Focus | Deliverable |
|---|---|---|
| 1 | Limiter core | Token bucket only, Lua atomic, `/v1/check` against real Redis, race test passes |
| 2 | Limiter complete | Other 2 algorithms, YAML hot-reload, `/v1/reconcile`, `/v1/quota/:key`, metrics, structured logs |
| 3 | Gateway core | Auth, Groq adapter, `/v1/chat/completions` non-streaming, calls limiter, usage_log writes |
| 4 | Gateway complete | SSE streaming, all 3 providers, reconciliation end-to-end, full observability |
| 5 | Dashboard | GitHub OAuth, key management, usage view, public metrics page |
| 6 | Polish | Load tests run, README, architecture docs, deploy to VPS, optional blog post |

### 12.1 Hard scope rules

- If a feature is not in this spec, it goes in `FUTURE_WORK.md`. No exceptions during the 6 weeks.
- README skeleton exists in week 1; final README is written in week 6.
- Blog post is a stretch goal. Ship without it if week 6 runs short.
- No CI optimization, no Kubernetes, no Terraform, no Helm, no service mesh, no message queue.

### 12.2 FUTURE_WORK.md (created day one)

- Multi-region replication
- gRPC interface alongside HTTP
- Per-team quotas
- Email alerts when approaching limits
- Billing / paid tiers
- OpenAI + Anthropic adapters tested with real keys
- WebSocket dashboard updates
- Mobile-friendly dashboard layout
- Multi-dimensional quotas (request count + tokens + dollars simultaneously)
- Daily rollup table for `usage_log` aggregations

## 13. Risks

1. **Free-tier provider rate limits during demo.** Gateway sets its own per-key rate limit below provider limits so Throttle hits its own limit first.
2. **Token-counting accuracy varies by provider.** `cost_usd` is "best-known cost"; this is a quota system, not a billing system. Documented in README.
3. **Reservation TTL race.** Long completions could exceed default 60s TTL. LLM-spend rules use 5-min TTL; reconcile is idempotent.
4. **GitHub OAuth callback config.** OAuth config in env vars, single source of truth, documented in `deploy/README.md`.
5. **LISTEN/NOTIFY is not durable.** A missed NOTIFY means a revoked key works for up to 5 more minutes. Acceptable; production fix is Redis pub/sub or periodic refresh (FUTURE_WORK).
6. **Load tests on the VPS measure the VPS.** Tests run from a separate machine; setup documented in `loadtest/README.md`. README numbers must match the documented setup exactly.
7. **Dashboard scope drift.** Highest-risk piece for eating week 5 and week 6. Strict rule: if not in §8.1, it is future work.

## 14. Locked decisions

- Language: Go (monoglot).
- Architecture: HTTP between gateway and limiter (not gRPC, not embedded library).
- Provider strategy: free-tier trio (Groq, Gemini, Together AI). $0 demo cost.
- Auth: GitHub OAuth (dashboard) + API keys (gateway).
- Quota model: dollar-cost with two-phase reservation/reconciliation.
- Deploy: single VPS, docker-compose, Caddy front.
- Demo shape: read-only public dashboard; private API keys handed out by maintainer.
- Dashboard stack: React + Vite + Tailwind.
- Default per-user demo quota: $0.10/day.
- API key prefix: `ai_live_`.
- Project name: Throttle.
- License: unlicensed (all rights reserved).
