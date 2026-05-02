# Throttle

![Go](https://img.shields.io/badge/Go-1.24-00ADD8?style=flat&logo=go&logoColor=white)
![PostgreSQL](https://img.shields.io/badge/PostgreSQL-pgx%2Fv5-4169E1?style=flat&logo=postgresql&logoColor=white)
![Redis](https://img.shields.io/badge/Redis-go--redis%2Fv9-DC382D?style=flat&logo=redis&logoColor=white)
![React](https://img.shields.io/badge/React-18-61DAFB?style=flat&logo=react&logoColor=black)
![TypeScript](https://img.shields.io/badge/TypeScript-5-3178C6?style=flat&logo=typescript&logoColor=white)
![Docker](https://img.shields.io/badge/Docker-Compose-2496ED?style=flat&logo=docker&logoColor=white)
![Prometheus](https://img.shields.io/badge/Prometheus-metrics-E6522C?style=flat&logo=prometheus&logoColor=white)
![License](https://img.shields.io/badge/license-MIT-green?style=flat)

> A self-hosted AI API gateway with a standalone, Redis-backed rate limiter.

Throttle sits in front of LLM provider APIs (Groq, Gemini, Together AI) and enforces per-user spend and request quotas — with atomic Lua-based rate limiting, an OpenAI-compatible proxy interface, GitHub OAuth, and a React dashboard for usage visibility.

---

## What it does

- **Proxies LLM requests** through an OpenAI-compatible `/v1/chat/completions` endpoint to multiple upstream providers
- **Enforces rate limits** using a dedicated limiter service — token bucket for cost-based spend, fixed window for request counts
- **Tracks usage** per API key: tokens, cost in USD, latency, model
- **Issues and revokes API keys** with a prefix/hash scheme (never stores raw keys)
- **Exposes a React dashboard** for authenticated users to view quotas, usage history, and manage keys
- **Reconciles estimated vs actual cost** post-response so buckets stay accurate

---

## Architecture

```
Browser / API client
        │
        ▼
   [Gateway :8080]  ── pre-flight check ──▶  [Limiter :8081]
        │                                          │
        │  (allowed)                          Redis (atomic Lua)
        │
        ▼
  Provider Router
  ┌─────┬──────┬────────┐
 Groq  Gemini Together  …
        │
        ▼
  Post-flight reconcile ──▶ Limiter (adjust bucket by actual cost)
        │
        ▼
  Postgres (usage log, keys, quotas)
```

**Two independent services:**

| Service   | Role                                                       |
| --------- | ---------------------------------------------------------- |
| `gateway` | Auth, provider routing, usage logging, limiter integration |
| `limiter` | Quota enforcement, reservation management, metrics         |

**Data stores:**

| Store      | Responsibility                                                                 |
| ---------- | ------------------------------------------------------------------------------ |
| Redis      | Source of truth for rate limit state — all mutations run as atomic Lua scripts |
| PostgreSQL | Users, API keys, quota assignments, usage logs                                 |

---

## Tech Stack

**Backend**

- Go 1.24 — `cmd/gateway`, `cmd/limiter`, `cmd/migrate`
- [pgx/v5](https://github.com/jackc/pgx) + [sqlc](https://sqlc.dev) — type-safe PostgreSQL queries
- [go-redis/v9](https://github.com/redis/go-redis) — Redis client
- [zerolog](https://github.com/rs/zerolog) — structured JSON logging
- [Prometheus](https://github.com/prometheus/client_golang) — metrics on limiter port `:8082`
- [golang-migrate](https://github.com/golang-migrate/migrate) — SQL migrations
- [golang-jwt/jwt](https://github.com/golang-jwt/jwt) — session tokens
- [fsnotify](https://github.com/fsnotify/fsnotify) — hot-reload of rate limit rules

**Frontend**

- React 18 + TypeScript, Vite, Tailwind CSS
- React Router v6, TanStack Query

**Infrastructure**

- Docker + Docker Compose (dev and prod configs)
- Caddy (reverse proxy / TLS termination)
- GitHub Actions CI

---

## Rate Limiting Algorithms

All algorithms execute as **atomic Redis Lua scripts** — no application-level locking needed.

| Algorithm              | Use case                                       | Notes                                                                                  |
| ---------------------- | ---------------------------------------------- | -------------------------------------------------------------------------------------- |
| **Token bucket**       | Cost-based spend limits (daily, per-minute)    | Supports fractional costs, continuous refill, temporary negative balance on over-debit |
| **Fixed window**       | Request counts (signup throttle, key issuance) | Simple counter with window reset, cheap in Redis                                       |
| **Sliding window log** | Accurate small-window event counting           | Redis sorted set, best for anomaly inspection                                          |

**Example rule config** (`config/rules.yaml`):

```yaml
rules:
    llm_spend_daily:
        algorithm: token_bucket
        capacity: 1.00 # $1.00 daily budget
        refill_per_second: 0.0000115740
        on_redis_error: fail_closed

    signup_per_ip:
        algorithm: fixed_window
        window_seconds: 3600
        max: 5
        on_redis_error: fail_open
```

Rules hot-reload via `fsnotify` — invalid configs keep the last good state active.

---

## Project Structure

```
throttle/
├── cmd/
│   ├── gateway/        # Gateway service entry point
│   ├── limiter/        # Limiter service entry point
│   └── migrate/        # DB migration runner
├── internal/
│   ├── gateway/        # Auth, providers, OAuth, streaming, usage writer
│   ├── limiter/        # Algorithms, Redis ops, Lua scripts, config, metrics
│   └── store/postgres/ # sqlc-generated DB layer + schema
├── migrations/         # SQL migration files
├── config/             # rules.yaml, pricing.yaml
├── deploy/             # Dockerfiles, docker-compose, Caddyfile, .env.example
├── web/                # React/Vite dashboard
└── docs/               # Architecture, algorithms, failure modes
```

---

## Getting Started

### Prerequisites

- [Docker](https://docs.docker.com/get-docker/) and Docker Compose
- [Node.js](https://nodejs.org/) 18+ (for the dashboard)
- Go 1.24+ (only if building locally outside Docker)

### 1. Clone the repo

```bash
git clone https://github.com/habibalfauzan1/throttle.git
cd throttle
```

### 2. Start backend services

```bash
make dev
```

This starts Postgres, Redis, the limiter, and the gateway — all in Docker. The compose stack also runs a one-shot schema bootstrap before the gateway starts.

| Service         | Address                         |
| --------------- | ------------------------------- |
| Gateway         | `http://localhost:8080`         |
| Limiter         | `http://localhost:8081`         |
| Limiter metrics | `http://localhost:8082/metrics` |
| PostgreSQL      | `localhost:5432`                |
| Redis           | `localhost:6379`                |

### 3. Verify the backend

```bash
curl http://localhost:8080/healthz   # {"ok":true}
curl http://localhost:8081/healthz   # JSON quota health
curl http://localhost:8080/v1/models # [] until provider keys are set
```

### 4. Start the dashboard

```bash
cd web
npm install
npm run dev
```

Vite serves the dashboard at `http://localhost:5173` and proxies `/api`, `/v1`, and `/healthz` to the gateway.

---

## Configuration

The backend starts without any credentials — some features are disabled until you supply them.

### Provider API keys (optional)

Set any of these in `deploy/.env` to enable real upstream calls:

```env
GROQ_API_KEY=
GEMINI_API_KEY=
TOGETHER_API_KEY=
```

### GitHub OAuth (optional)

Required for dashboard sign-in. Create an OAuth app at [github.com/settings/applications](https://github.com/settings/applications/new) with callback `http://localhost:8080/api/oauth/github/callback`.

```env
GITHUB_CLIENT_ID=
GITHUB_CLIENT_SECRET=
GITHUB_REDIRECT_URL=http://localhost:8080/api/oauth/github/callback
```

Without these, the gateway still starts but login returns `503`.

### Admin token (optional)

Required to issue API keys via the admin endpoint:

```bash
# Generate a secure token
openssl rand -hex 32

# Issue a key
curl -X POST http://localhost:8080/api/admin/issue-key \
  -H "Authorization: Bearer <ADMIN_TOKEN>" \
  -H "Content-Type: application/json" \
  -d '{"user_id": 1, "name": "test-key"}'
```

---

## API Reference

| Method | Path                   | Auth        | Description                        |
| ------ | ---------------------- | ----------- | ---------------------------------- |
| `POST` | `/v1/chat/completions` | API key     | OpenAI-compatible chat completions |
| `GET`  | `/v1/models`           | API key     | List available models              |
| `GET`  | `/api/me`              | Session     | Current user info                  |
| `GET`  | `/api/keys`            | Session     | List API keys                      |
| `GET`  | `/api/usage`           | Session     | Usage history                      |
| `GET`  | `/api/usage/recent`    | Session     | Recent usage                       |
| `GET`  | `/api/quotas`          | Session     | Current quota status               |
| `GET`  | `/api/public/metrics`  | None        | Public Prometheus metrics          |
| `POST` | `/api/admin/issue-key` | Admin token | Issue a new API key                |

---

## Database Schema

```
users              api_keys             quota_assignments
─────────────      ─────────────────    ─────────────────
id (PK)            id (PK)              id (PK)
github_id          user_id → users      user_id → users
github_login       name                 rule_name
avatar_url         key_prefix
created_at         key_last4            usage_log
                   key_hash (bcrypt)    ─────────────────
                   prefix_hash          id (PK)
                   revoked_at           api_key_id → api_keys
                   created_at           user_id → users
                                        model
                                        input_tokens / output_tokens
                                        cost_usd
                                        status / latency_ms
                                        created_at
```

---

## Running Tests

```bash
# Unit tests
make test

# With race detector
make test-race

# Integration tests (requires Docker)
make test-integration
```

Integration tests spin up real Postgres and Redis instances via [testcontainers-go](https://github.com/testcontainers/testcontainers-go).

---

## Production Deployment

The repo includes a full production deploy layer:

```
deploy/
├── Dockerfile.gateway
├── Dockerfile.limiter
├── Dockerfile.dashboard
├── docker-compose.prod.yml
├── Caddyfile              # Reverse proxy + TLS
├── .env.example           # Copy to .env and populate
scripts/
├── vps-bootstrap.sh       # One-time VPS setup
└── deploy.sh              # Deploy / redeploy
```

```bash
# On the VPS
cp deploy/.env.example deploy/.env
# Edit deploy/.env with real values

bash scripts/vps-bootstrap.sh
bash scripts/deploy.sh
```

Caddy handles TLS termination automatically via Let's Encrypt.

---
