# Throttle

Self-hosted AI gateway with a standalone Redis-backed rate limiter in front of it.

## Components

- `limiter` - Go HTTP service for quota checks, reconciliation, quota inspection, health, and metrics
- `gateway` - Go OpenAI-compatible gateway with provider routing, auth, usage logging, and limiter integration
- `web` - React/Vite dashboard scaffold for public and authenticated views

## Current Status

### Working

- Limiter service and its test suite
- Gateway core backend paths:
  - `/v1/chat/completions`
  - `/v1/models`
  - `/api/me`
  - `/api/keys`
  - `/api/usage`
  - `/api/usage/recent`
  - `/api/quotas`
  - `/api/public/metrics`
  - `/api/admin/issue-key` when `ADMIN_TOKEN` is configured
- Dashboard routes and UI:
  - `/`
  - `/metrics`
  - `/login`
  - `/app`
  - `/app/keys`
  - `/app/usage`
  - `/app/quotas`
- Local dev backend stack in Docker:
  - `redis`
  - `postgres`
  - schema bootstrap
  - `limiter`
  - `gateway`
- Production deploy assets:
  - `Dockerfile.dashboard`
  - `docker-compose.prod.yml`
  - `Caddyfile`
  - `deploy/.env.example`
  - deploy/bootstrap scripts

### Partial

- GitHub OAuth works only when real GitHub OAuth env vars are supplied
- Chat completions work only when at least one provider API key is supplied
- Production deployment still requires a real VPS, populated env file, and provider credentials for live traffic

### Manual Final Step

- Run the production deploy flow against a real VPS and fill in `deploy/.env`

## Dev Workflow

The repo now has one honest local dev story:

- Backend and infra run in Docker
- Frontend runs on the host with Vite

### 1. Start backend services

```bash
docker compose -f deploy/docker-compose.dev.yml up --build
```

Or:

```bash
make dev
```

This brings up:

- `postgres` on `localhost:5432`
- `redis` on `localhost:6379`
- `limiter` on `localhost:8081`
- limiter metrics on `localhost:8082`
- `gateway` on `localhost:8080`

The compose stack also runs a one-shot schema bootstrap container before the gateway starts.

### 2. Verify the backend

```bash
curl -s http://localhost:8080/healthz
curl -s http://localhost:8081/healthz
curl -s http://localhost:8080/v1/models
```

Expected behavior:

- `gateway /healthz` returns `{ "ok": true }`
- `limiter /healthz` returns JSON health output
- `/v1/models` returns an empty list until provider API keys are configured

### 3. Run the dashboard on the host

```bash
cd web
npm install
npm run dev
```

Vite serves the app on `http://localhost:5173` and proxies `/api`, `/v1`, and `/healthz` to the gateway on `localhost:8080`.

## Optional Environment

The backend starts without OAuth or provider credentials, but some features stay disabled until you supply them.

### GitHub OAuth

Set these if you want dashboard sign-in to work:

- `GITHUB_CLIENT_ID`
- `GITHUB_CLIENT_SECRET`
- `GITHUB_REDIRECT_URL`

Without them, the gateway still starts, but GitHub login endpoints return `503`.

### Provider keys

Set any of these to enable real upstream model calls:

- `GROQ_API_KEY`
- `TOGETHER_API_KEY`
- `GEMINI_API_KEY`

Without them, the gateway still starts, but chat completions and model listing stay effectively empty/disabled.

## Repo Priorities

The next cleanup/build steps should stay focused on product completeness, not more architecture:

1. Populate provider credentials and OAuth/admin env for the environment you actually want to run.
2. Run the VPS bootstrap and deploy scripts against a real server.
3. Exercise the live stack with real provider traffic and issued keys.
4. Avoid adding new providers or new product surfaces until that production smoke test is complete.

## Architecture Notes

- Redis is the source of truth for limiter state and reservations.
- Postgres stores users, API keys, quota assignments, and usage logs.
- The gateway performs pre-flight limiter checks, provider calls, and post-flight reconciliation.
- The dashboard is now a real consumer of the gateway APIs and the prod deploy layer is checked into the repo.

## Benchmarks

See [loadtest/README.md](loadtest/README.md) and [loadtest/k6_limiter.js](loadtest/k6_limiter.js).
