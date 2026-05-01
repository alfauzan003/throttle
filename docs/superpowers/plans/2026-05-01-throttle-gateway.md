# Throttle Gateway Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build the OpenAI-compatible LLM gateway: a Go binary serving `/v1/chat/completions` (streaming + non-streaming), `/v1/models`, plus dashboard auth/API endpoints under `/api/`. Calls the limiter HTTP pre-flight (estimated USD cost) → proxies to one of three free-tier providers (Groq, Gemini, Together AI) → calls limiter post-flight (actual cost) → writes async to Postgres `usage_log`.

**Architecture:** Single Go binary (`cmd/gateway`) serving HTTP. Three Postgres tables (`users`, `api_keys`, `quota_assignments`, `usage_log`) accessed via sqlc. Provider abstraction layer with three adapters. tiktoken-go for pre-flight cost estimation; provider-reported usage for reconciliation. GitHub OAuth for dashboard sessions. API keys for gateway calls. In-memory LRU cache for key auth, invalidated via Postgres `LISTEN/NOTIFY`.

**Tech Stack:** Go 1.22+, Postgres 16, `github.com/jackc/pgx/v5`, `sqlc`, `golang-migrate`, `github.com/redis/go-redis/v9` (only for limiter HTTP client errors classified by status), `github.com/pkoukk/tiktoken-go`, `github.com/golang-jwt/jwt/v5` (HMAC session cookies), `github.com/google/uuid`, `golang.org/x/oauth2`, BoltDB (`go.etcd.io/bbolt`) for reconcile retry queue.

**Spec:** [docs/superpowers/specs/2026-05-01-throttle-design.md](../specs/2026-05-01-throttle-design.md)

**Depends on:** Plan 1 (limiter) complete and v0.1.0 tagged. The limiter must be running on `localhost:8081` for integration tests.

**Locked decisions for this plan:**
- Limiter unreachable from gateway → **fail closed** (return 503 on `/v1/chat/completions`).
- Pre-flight token counting → **tiktoken-go** (approximate across providers; reconcile is authoritative).
- Streaming reconcile → fires when stream closes for any reason, **including mid-stream client disconnect**.
- `usage_log` write failure → best-effort, log and drop.
- All four Postgres tables (`users`, `api_keys`, `quota_assignments`, `usage_log`) built here.

---

## File Structure

```
migrations/
  0001_init.sql
internal/store/postgres/
  db.go                                # connection + LISTEN/NOTIFY
  queries.sql                          # sqlc input
  queries.sql.go                       # sqlc output (generated)
  models.go                            # sqlc output (generated)
  db_test.go
sqlc.yaml
internal/gateway/
  auth/
    apikey.go                          # generate, hash, parse
    apikey_test.go
    cache.go                           # LRU + LISTEN/NOTIFY invalidation
    cache_test.go
    session.go                         # JWT-cookie session
    session_test.go
    middleware.go                      # API-key middleware, session middleware
    middleware_test.go
  oauth/
    github.go                          # OAuth flow handlers
    github_test.go
  providers/
    provider.go                        # Provider interface + types
    pricing.go                         # YAML pricing loader
    pricing_test.go
    registry.go                        # model name → provider
    registry_test.go
    groq.go
    groq_test.go
    gemini.go
    gemini_test.go
    together.go
    together_test.go
  estimate/
    tokens.go                          # tiktoken-go wrapper
    tokens_test.go
  limiter_client/
    client.go                          # HTTP client to limiter
    client_test.go
  reconcile_queue/
    queue.go                           # BoltDB retry queue
    queue_test.go
  usage_writer/
    writer.go                          # async usage_log writer
    writer_test.go
  stream/
    sse.go                             # SSE forwarding + token tally
    sse_test.go
  server/
    server.go                          # HTTP handlers
    chat.go                            # POST /v1/chat/completions
    chat_test.go
    models.go                          # GET /v1/models
    public_metrics.go                  # GET /api/public/metrics
    api.go                             # /api/me, /api/keys, /api/usage, /api/quotas
    api_test.go
    middleware.go
config/
  pricing.yaml
cmd/gateway/main.go
deploy/
  Dockerfile.gateway
  docker-compose.dev.yml               # extended from Plan 1
testdata/
  groq_chat_response.json
  groq_chat_stream.txt
  gemini_chat_response.json
  together_chat_response.json
```

This plan is split into **5 sub-plans** because at 22+ tasks across 4 weeks of work it's too large to track in one document. Each sub-plan ends with working software you can demo:

- **Plan 2A: Postgres + Auth foundation** — DB up, migrations, sqlc, API key generation/auth, GitHub OAuth, sessions
- **Plan 2B: Provider layer + estimation** — provider interface, three adapters tested with fixtures, tiktoken estimation, pricing
- **Plan 2C: Limiter client + reconcile queue + usage writer** — the integration plumbing
- **Plan 2D: Chat completions endpoint (non-streaming first, then streaming)** — the main event
- **Plan 2E: Dashboard API endpoints + main wiring + deploy** — `/api/*` for the dashboard, main.go, Dockerfile

I'll write **2A** in full now and stub the others as headings + scope. We write each sub-plan in detail right before executing it, so type signatures from the previous sub-plan are already locked in code (not just on paper).

---

# Plan 2A: Postgres + Auth Foundation

**Goal:** Postgres up via docker-compose; migrations applied; sqlc-generated queries working; API key generation + auth middleware; GitHub OAuth login; session cookies. End state: a stranger can `curl /api/auth/github` → log in → `POST /api/keys` → receive an `ai_live_xxx` key once → use that key on a stub `/v1/echo` endpoint that returns the authenticated user.

## Task 1: Postgres + migration tooling

**Files:**
- Modify: `deploy/docker-compose.dev.yml` (add postgres service)
- Create: `migrations/0001_init.sql`
- Create: `cmd/migrate/main.go`
- Modify: `Makefile` (add migrate targets)

- [ ] **Step 1: Add Postgres to dev compose**

Edit `deploy/docker-compose.dev.yml`:

```yaml
services:
  redis:
    image: redis:7-alpine
    ports:
      - "6379:6379"

  postgres:
    image: postgres:16-alpine
    environment:
      POSTGRES_USER: throttle
      POSTGRES_PASSWORD: throttle
      POSTGRES_DB: throttle
    ports:
      - "5432:5432"
    volumes:
      - throttle_pgdata:/var/lib/postgresql/data
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U throttle"]
      interval: 5s
      timeout: 3s
      retries: 5

  limiter:
    build:
      context: ..
      dockerfile: deploy/Dockerfile.limiter
    depends_on:
      - redis
    ports:
      - "8081:8081"
      - "8082:8082"
    volumes:
      - ../config:/config:ro

volumes:
  throttle_pgdata:
```

- [ ] **Step 2: Write the initial migration**

Create `migrations/0001_init.sql`:

```sql
-- +migrate Up
CREATE TABLE users (
    id              BIGSERIAL PRIMARY KEY,
    github_id       BIGINT UNIQUE NOT NULL,
    github_login    TEXT NOT NULL,
    avatar_url      TEXT,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE api_keys (
    id              BIGSERIAL PRIMARY KEY,
    user_id         BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name            TEXT NOT NULL,
    key_prefix      TEXT NOT NULL,
    key_last4       TEXT NOT NULL,
    key_hash        TEXT NOT NULL,
    prefix_hash     TEXT NOT NULL,
    revoked_at      TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX api_keys_prefix_hash_active_idx
    ON api_keys (prefix_hash) WHERE revoked_at IS NULL;
CREATE INDEX api_keys_user_id_idx ON api_keys (user_id);

CREATE TABLE quota_assignments (
    id              BIGSERIAL PRIMARY KEY,
    user_id         BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    rule_name       TEXT NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (user_id, rule_name)
);

CREATE TABLE usage_log (
    id              BIGSERIAL PRIMARY KEY,
    api_key_id      BIGINT NOT NULL REFERENCES api_keys(id),
    user_id         BIGINT NOT NULL REFERENCES users(id),
    model           TEXT NOT NULL,
    input_tokens    INTEGER NOT NULL,
    output_tokens   INTEGER NOT NULL,
    cost_usd        NUMERIC(12, 8) NOT NULL,
    status          TEXT NOT NULL,
    latency_ms      INTEGER NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX usage_log_user_created_idx ON usage_log (user_id, created_at DESC);
CREATE INDEX usage_log_apikey_created_idx ON usage_log (api_key_id, created_at DESC);

-- Notify channel for cache invalidation when keys are revoked.
CREATE OR REPLACE FUNCTION notify_api_key_change() RETURNS TRIGGER AS $$
BEGIN
    PERFORM pg_notify('api_keys_changed', NEW.prefix_hash);
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER api_keys_changed_trg
    AFTER UPDATE OF revoked_at ON api_keys
    FOR EACH ROW EXECUTE FUNCTION notify_api_key_change();
```

- [ ] **Step 3: Add migrate dependency**

Run: `go get -tool github.com/golang-migrate/migrate/v4/cmd/migrate@v4.17.1` (Go 1.24+) — or for Go 1.22:

`go get github.com/golang-migrate/migrate/v4@v4.17.1`

Then install the CLI separately for local dev:
```
go install github.com/golang-migrate/migrate/v4/cmd/migrate@v4.17.1
```

- [ ] **Step 4: Add Makefile targets**

Append to `Makefile`:

```makefile
DB_URL ?= postgres://throttle:throttle@localhost:5432/throttle?sslmode=disable

migrate-up:
	migrate -path migrations -database "$(DB_URL)" up

migrate-down:
	migrate -path migrations -database "$(DB_URL)" down 1

migrate-force:
	migrate -path migrations -database "$(DB_URL)" force $(VERSION)
```

- [ ] **Step 5: Bring up the stack**

Run: `docker compose -f deploy/docker-compose.dev.yml up -d postgres redis`

Wait for healthcheck. Check: `docker compose -f deploy/docker-compose.dev.yml ps`

- [ ] **Step 6: Apply migration**

Run: `make migrate-up`

Verify with: `psql "$DB_URL" -c '\dt'`

Expected: 4 tables (`users`, `api_keys`, `quota_assignments`, `usage_log`).

- [ ] **Step 7: Commit**

```bash
git add migrations/ deploy/docker-compose.dev.yml Makefile go.mod go.sum
git commit -m "feat(gateway): Postgres schema and migration tooling"
```

---

## Task 2: sqlc setup and base queries

**Files:**
- Create: `sqlc.yaml`
- Create: `internal/store/postgres/queries.sql`
- Create: `internal/store/postgres/db.go`
- Create: `internal/store/postgres/db_test.go`

- [ ] **Step 1: Install sqlc CLI**

Run: `go install github.com/sqlc-dev/sqlc/cmd/sqlc@v1.27.0`

- [ ] **Step 2: Add pgx dependency**

Run: `go get github.com/jackc/pgx/v5/pgxpool github.com/jackc/pgx/v5`

- [ ] **Step 3: Configure sqlc**

Create `sqlc.yaml`:

```yaml
version: "2"
sql:
  - engine: postgresql
    queries: internal/store/postgres/queries.sql
    schema: migrations
    gen:
      go:
        package: postgres
        out: internal/store/postgres
        sql_package: pgx/v5
        emit_pointers_for_null_types: true
        emit_json_tags: true
```

- [ ] **Step 4: Write queries**

Create `internal/store/postgres/queries.sql`:

```sql
-- name: GetUserByGithubID :one
SELECT * FROM users WHERE github_id = $1;

-- name: CreateUser :one
INSERT INTO users (github_id, github_login, avatar_url)
VALUES ($1, $2, $3)
RETURNING *;

-- name: UpsertUser :one
INSERT INTO users (github_id, github_login, avatar_url)
VALUES ($1, $2, $3)
ON CONFLICT (github_id) DO UPDATE SET
    github_login = EXCLUDED.github_login,
    avatar_url = EXCLUDED.avatar_url
RETURNING *;

-- name: GetUserByID :one
SELECT * FROM users WHERE id = $1;

-- name: CreateAPIKey :one
INSERT INTO api_keys (user_id, name, key_prefix, key_last4, key_hash, prefix_hash)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: GetActiveKeysByPrefixHash :many
SELECT k.*, u.github_login
FROM api_keys k
JOIN users u ON u.id = k.user_id
WHERE k.prefix_hash = $1 AND k.revoked_at IS NULL;

-- name: ListUserKeys :many
SELECT id, user_id, name, key_prefix, key_last4, revoked_at, created_at
FROM api_keys
WHERE user_id = $1
ORDER BY created_at DESC;

-- name: RevokeAPIKey :exec
UPDATE api_keys SET revoked_at = now()
WHERE id = $1 AND user_id = $2 AND revoked_at IS NULL;

-- name: CountActiveKeysToday :one
SELECT COUNT(*) FROM api_keys
WHERE user_id = $1 AND created_at > now() - INTERVAL '24 hours';

-- name: AssignQuotaRule :exec
INSERT INTO quota_assignments (user_id, rule_name)
VALUES ($1, $2)
ON CONFLICT (user_id, rule_name) DO NOTHING;

-- name: ListUserQuotaRules :many
SELECT rule_name FROM quota_assignments WHERE user_id = $1;

-- name: InsertUsageLog :exec
INSERT INTO usage_log (
    api_key_id, user_id, model, input_tokens, output_tokens,
    cost_usd, status, latency_ms
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: GetUsageDailyForUser :many
SELECT
    date_trunc('day', created_at)::timestamptz AS day,
    model,
    SUM(input_tokens)::bigint AS input_tokens,
    SUM(output_tokens)::bigint AS output_tokens,
    SUM(cost_usd) AS cost_usd
FROM usage_log
WHERE user_id = $1 AND created_at > now() - $2::interval
GROUP BY 1, 2
ORDER BY 1 DESC, 2 ASC;

-- name: GetRecentUsageForUser :many
SELECT u.*, k.key_prefix, k.key_last4
FROM usage_log u
JOIN api_keys k ON k.id = u.api_key_id
WHERE u.user_id = $1
ORDER BY u.created_at DESC
LIMIT $2 OFFSET $3;
```

- [ ] **Step 5: Run sqlc**

Run: `sqlc generate`

Expected: `models.go`, `queries.sql.go` created in `internal/store/postgres/`.

- [ ] **Step 6: Create the connection wrapper**

Create `internal/store/postgres/db.go`:

```go
package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type DB struct {
	Pool    *pgxpool.Pool
	Queries *Queries
}

type Config struct {
	URL              string
	MaxConns         int32
	MinConns         int32
	HealthCheckEvery time.Duration
}

func Open(ctx context.Context, cfg Config) (*DB, error) {
	if cfg.MaxConns == 0 {
		cfg.MaxConns = 10
	}
	if cfg.MinConns == 0 {
		cfg.MinConns = 2
	}
	if cfg.HealthCheckEvery == 0 {
		cfg.HealthCheckEvery = 30 * time.Second
	}
	pcfg, err := pgxpool.ParseConfig(cfg.URL)
	if err != nil {
		return nil, fmt.Errorf("parse pg url: %w", err)
	}
	pcfg.MaxConns = cfg.MaxConns
	pcfg.MinConns = cfg.MinConns
	pcfg.HealthCheckPeriod = cfg.HealthCheckEvery

	pool, err := pgxpool.NewWithConfig(ctx, pcfg)
	if err != nil {
		return nil, fmt.Errorf("connect: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping: %w", err)
	}
	return &DB{Pool: pool, Queries: New(pool)}, nil
}

func (d *DB) Close() { d.Pool.Close() }
```

- [ ] **Step 7: Write a smoke test**

Create `internal/store/postgres/db_test.go`:

```go
//go:build integration

package postgres

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestDB_OpenAndPing(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		url = "postgres://throttle:throttle@localhost:5432/throttle?sslmode=disable"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	db, err := Open(ctx, Config{URL: url})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
}
```

- [ ] **Step 8: Run the test**

Run: `go test -tags=integration ./internal/store/postgres/...`

Expected: PASS (requires `make migrate-up` to have run first).

- [ ] **Step 9: Commit**

```bash
git add sqlc.yaml internal/store/postgres/ go.mod go.sum
git commit -m "feat(gateway): sqlc queries and Postgres connection wrapper"
```

---

## Task 3: API key generation, hashing, parsing

**Files:**
- Create: `internal/gateway/auth/apikey.go`
- Create: `internal/gateway/auth/apikey_test.go`

- [ ] **Step 1: Write the failing test**

Create `internal/gateway/auth/apikey_test.go`:

```go
package auth

import (
	"strings"
	"testing"
)

func TestGenerateKey_FormatAndUniqueness(t *testing.T) {
	a, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	b, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	if a.Plain == b.Plain {
		t.Fatal("two generated keys collided")
	}
	if !strings.HasPrefix(a.Plain, "ai_live_") {
		t.Fatalf("missing prefix: %s", a.Plain)
	}
	// 8 ("ai_live_") + 26 random = 34 chars
	if len(a.Plain) != 34 {
		t.Fatalf("want 34 chars, got %d", len(a.Plain))
	}
	if a.Last4 != a.Plain[len(a.Plain)-4:] {
		t.Fatalf("last4 mismatch")
	}
	if a.Prefix != a.Plain[:10] {
		t.Fatalf("prefix mismatch")
	}
}

func TestVerifyKey_Roundtrip(t *testing.T) {
	k, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	if !VerifyKey(k.Plain, k.Hash) {
		t.Fatal("verify failed for matching key")
	}
	if VerifyKey("ai_live_wrongwrongwrongwrongwrong00", k.Hash) {
		t.Fatal("verify accepted wrong key")
	}
}

func TestPrefixHash_StableAcrossCalls(t *testing.T) {
	k, _ := GenerateKey()
	h1 := PrefixHash(k.Plain)
	h2 := PrefixHash(k.Plain)
	if h1 != h2 {
		t.Fatal("prefix hash should be deterministic")
	}
	if h1 == "" {
		t.Fatal("empty prefix hash")
	}
}

func TestPrefixHash_DiffersAcrossKeys(t *testing.T) {
	a, _ := GenerateKey()
	b, _ := GenerateKey()
	if PrefixHash(a.Plain) == PrefixHash(b.Plain) {
		t.Fatal("prefix hashes collided")
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/gateway/auth/...`

Expected: FAIL — undefined symbols.

- [ ] **Step 3: Implement**

Create `internal/gateway/auth/apikey.go`:

```go
package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	"golang.org/x/crypto/bcrypt"
)

const (
	KeyPrefix    = "ai_live_"
	keyRandomLen = 26
	prefixLen    = 10 // "ai_live_" + 2 random
)

type GeneratedKey struct {
	Plain  string // shown to the user once
	Prefix string // first 10 chars (plaintext, indexed in DB)
	Last4  string // last 4 chars (for UI display)
	Hash   string // bcrypt of Plain (durable comparison)
}

const alphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

func GenerateKey() (GeneratedKey, error) {
	body := make([]byte, keyRandomLen)
	buf := make([]byte, keyRandomLen)
	if _, err := rand.Read(buf); err != nil {
		return GeneratedKey{}, fmt.Errorf("rand: %w", err)
	}
	for i, b := range buf {
		body[i] = alphabet[int(b)%len(alphabet)]
	}
	plain := KeyPrefix + string(body)

	hash, err := bcrypt.GenerateFromPassword([]byte(plain), bcrypt.DefaultCost)
	if err != nil {
		return GeneratedKey{}, fmt.Errorf("bcrypt: %w", err)
	}
	return GeneratedKey{
		Plain:  plain,
		Prefix: plain[:prefixLen],
		Last4:  plain[len(plain)-4:],
		Hash:   string(hash),
	}, nil
}

func VerifyKey(plain, hash string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(plain)) == nil
}

// PrefixHash hashes the first 8 characters of the key (i.e. "ai_live_").
// We index this in the DB to scope candidate rows for bcrypt verification.
// Note: the first 8 chars are the literal prefix and identical for every key;
// the discriminating bytes are positions 8 and 9. We hash positions 0–9 to
// keep the indexed value 64 bytes (sha256 hex) and not leak any plaintext suffix.
func PrefixHash(plain string) string {
	if len(plain) < prefixLen {
		return ""
	}
	sum := sha256.Sum256([]byte(plain[:prefixLen]))
	return hex.EncodeToString(sum[:])
}

func ParsePlainKey(s string) (string, error) {
	if len(s) != len(KeyPrefix)+keyRandomLen {
		return "", fmt.Errorf("invalid key length")
	}
	if s[:len(KeyPrefix)] != KeyPrefix {
		return "", fmt.Errorf("invalid key prefix")
	}
	return s, nil
}
```

- [ ] **Step 4: Add bcrypt dep**

Run: `go get golang.org/x/crypto/bcrypt`

- [ ] **Step 5: Run tests**

Run: `go test ./internal/gateway/auth/... -v`

Expected: PASS.

- [ ] **Step 6: Commit**

```bash
git add internal/gateway/auth/apikey.go internal/gateway/auth/apikey_test.go go.mod go.sum
git commit -m "feat(gateway): API key generation, hashing, prefix hash"
```

---

I'm going to stop the per-step expansion of Plan 2A here and write the remaining tasks in this sub-plan, then leave 2B–2E as scope-only stubs to be expanded just before execution. Each remaining task in 2A still has full code but I'll be terser in the prose between code blocks.

---

## Task 4: API key cache with LISTEN/NOTIFY invalidation

**Files:**
- Create: `internal/gateway/auth/cache.go`
- Create: `internal/gateway/auth/cache_test.go`

- [ ] **Step 1: Write the failing test**

Create `internal/gateway/auth/cache_test.go`:

```go
package auth

import (
	"sync/atomic"
	"testing"
	"time"
)

func TestCache_HitAndMiss(t *testing.T) {
	c := NewCache(100, time.Minute)
	if _, ok := c.Get("ph-1"); ok {
		t.Fatal("expected miss")
	}
	c.Put("ph-1", &Identity{UserID: 7, KeyID: 42})
	got, ok := c.Get("ph-1")
	if !ok || got.UserID != 7 || got.KeyID != 42 {
		t.Fatalf("expected hit, got %+v ok=%v", got, ok)
	}
}

func TestCache_TTLExpiry(t *testing.T) {
	c := NewCache(100, 50*time.Millisecond)
	c.Put("ph-x", &Identity{UserID: 1})
	time.Sleep(80 * time.Millisecond)
	if _, ok := c.Get("ph-x"); ok {
		t.Fatal("expected expiry")
	}
}

func TestCache_InvalidateRemovesEntry(t *testing.T) {
	c := NewCache(100, time.Minute)
	c.Put("ph-y", &Identity{UserID: 1})
	c.Invalidate("ph-y")
	if _, ok := c.Get("ph-y"); ok {
		t.Fatal("expected miss after invalidate")
	}
}

func TestCache_EvictsLRU(t *testing.T) {
	c := NewCache(2, time.Minute)
	c.Put("a", &Identity{UserID: 1})
	c.Put("b", &Identity{UserID: 2})
	c.Get("a")                              // touch a
	c.Put("c", &Identity{UserID: 3})        // evicts b
	if _, ok := c.Get("b"); ok {
		t.Fatal("b should have been evicted")
	}
	if _, ok := c.Get("a"); !ok {
		t.Fatal("a should still be present")
	}
}

func TestCache_ConcurrentSafe(t *testing.T) {
	c := NewCache(1000, time.Minute)
	var wg atomicWG
	wg.Add(50)
	for i := 0; i < 50; i++ {
		go func(n int) {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				k := "k" + string(rune('a'+n%26))
				c.Put(k, &Identity{UserID: int64(n)})
				_, _ = c.Get(k)
			}
		}(i)
	}
	wg.Wait()
}

type atomicWG struct{ n atomic.Int32 }

func (w *atomicWG) Add(n int)  { w.n.Add(int32(n)) }
func (w *atomicWG) Done()      { w.n.Add(-1) }
func (w *atomicWG) Wait()      { for w.n.Load() > 0 { time.Sleep(time.Millisecond) } }
```

- [ ] **Step 2: Implement**

Create `internal/gateway/auth/cache.go`:

```go
package auth

import (
	"container/list"
	"sync"
	"time"
)

type Identity struct {
	UserID    int64
	KeyID     int64
	GithubLogin string
}

type cacheEntry struct {
	prefixHash string
	identity   *Identity
	expiresAt  time.Time
	elem       *list.Element
}

type Cache struct {
	mu      sync.Mutex
	max     int
	ttl     time.Duration
	entries map[string]*cacheEntry
	lru     *list.List // front = most recently used
}

func NewCache(max int, ttl time.Duration) *Cache {
	return &Cache{
		max:     max,
		ttl:     ttl,
		entries: make(map[string]*cacheEntry, max),
		lru:     list.New(),
	}
}

func (c *Cache) Get(prefixHash string) (*Identity, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[prefixHash]
	if !ok {
		return nil, false
	}
	if time.Now().After(e.expiresAt) {
		c.removeLocked(e)
		return nil, false
	}
	c.lru.MoveToFront(e.elem)
	return e.identity, true
}

func (c *Cache) Put(prefixHash string, id *Identity) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.entries[prefixHash]; ok {
		e.identity = id
		e.expiresAt = time.Now().Add(c.ttl)
		c.lru.MoveToFront(e.elem)
		return
	}
	e := &cacheEntry{prefixHash: prefixHash, identity: id, expiresAt: time.Now().Add(c.ttl)}
	e.elem = c.lru.PushFront(e)
	c.entries[prefixHash] = e
	for len(c.entries) > c.max {
		oldest := c.lru.Back()
		if oldest == nil {
			break
		}
		c.removeLocked(oldest.Value.(*cacheEntry))
	}
}

func (c *Cache) Invalidate(prefixHash string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.entries[prefixHash]; ok {
		c.removeLocked(e)
	}
}

func (c *Cache) removeLocked(e *cacheEntry) {
	delete(c.entries, e.prefixHash)
	c.lru.Remove(e.elem)
}

func (c *Cache) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.entries)
}
```

- [ ] **Step 3: Run tests**

Run: `go test ./internal/gateway/auth/... -race -v`

Expected: PASS.

- [ ] **Step 4: Add LISTEN/NOTIFY listener**

Append to `internal/gateway/auth/cache.go`:

```go
// ListenInvalidations subscribes to the Postgres `api_keys_changed` channel
// and invalidates cache entries when a key is revoked. Blocks until ctx
// is cancelled. Returns nil on clean shutdown.
//
// We accept a generic listener so this is testable without a real DB.
func (c *Cache) ListenInvalidations(ctx context.Context, l Listener) error {
	for {
		notif, err := l.Wait(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			// Surface error so caller can reconnect with backoff.
			return err
		}
		c.Invalidate(notif.Payload)
	}
}

type Notification struct {
	Channel string
	Payload string
}

type Listener interface {
	Wait(context.Context) (*Notification, error)
}
```

Add the import for `context` to that file.

- [ ] **Step 5: Commit**

```bash
git add internal/gateway/auth/cache.go internal/gateway/auth/cache_test.go
git commit -m "feat(gateway): API key LRU cache with TTL and Postgres-driven invalidation"
```

---

## Task 5: Postgres listener concrete implementation

**Files:**
- Create: `internal/store/postgres/listener.go`

- [ ] **Step 1: Implement**

Create `internal/store/postgres/listener.go`:

```go
package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/habibalfauzan1/throttle/internal/gateway/auth"
)

type PgListener struct {
	pool    *pgxpool.Pool
	conn    *pgxpool.Conn
	channel string
}

func NewListener(ctx context.Context, pool *pgxpool.Pool, channel string) (*PgListener, error) {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return nil, fmt.Errorf("acquire: %w", err)
	}
	if _, err := conn.Exec(ctx, "LISTEN "+pgx.Identifier{channel}.Sanitize()); err != nil {
		conn.Release()
		return nil, fmt.Errorf("LISTEN: %w", err)
	}
	return &PgListener{pool: pool, conn: conn, channel: channel}, nil
}

func (l *PgListener) Wait(ctx context.Context) (*auth.Notification, error) {
	n, err := l.conn.Conn().WaitForNotification(ctx)
	if err != nil {
		return nil, err
	}
	return &auth.Notification{Channel: n.Channel, Payload: n.Payload}, nil
}

func (l *PgListener) Close() {
	if l.conn != nil {
		l.conn.Release()
	}
}
```

- [ ] **Step 2: Build to verify**

Run: `go build ./...`

Expected: clean build.

- [ ] **Step 3: Commit**

```bash
git add internal/store/postgres/listener.go
git commit -m "feat(gateway): Postgres LISTEN/NOTIFY listener for cache invalidation"
```

---

## Task 6: Session JWT cookies

**Files:**
- Create: `internal/gateway/auth/session.go`
- Create: `internal/gateway/auth/session_test.go`

- [ ] **Step 1: Add jwt dep**

Run: `go get github.com/golang-jwt/jwt/v5`

- [ ] **Step 2: Write the failing test**

Create `internal/gateway/auth/session_test.go`:

```go
package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestSession_IssueAndParse(t *testing.T) {
	s := NewSessions(SessionConfig{Secret: []byte("test-secret-32bytes-long-or-more!"), TTL: time.Hour, CookieName: "throttle_session"})
	w := httptest.NewRecorder()
	if err := s.Issue(w, &Identity{UserID: 7, GithubLogin: "octocat"}); err != nil {
		t.Fatal(err)
	}
	resp := w.Result()
	cookies := resp.Cookies()
	if len(cookies) == 0 {
		t.Fatal("no cookie set")
	}
	if !cookies[0].HttpOnly || !cookies[0].Secure {
		t.Fatal("cookie must be HttpOnly and Secure")
	}

	req := httptest.NewRequest("GET", "/", nil)
	req.AddCookie(cookies[0])
	id, err := s.Parse(req)
	if err != nil {
		t.Fatal(err)
	}
	if id.UserID != 7 || id.GithubLogin != "octocat" {
		t.Fatalf("round-trip mismatch: %+v", id)
	}
}

func TestSession_RejectsExpiredToken(t *testing.T) {
	s := NewSessions(SessionConfig{Secret: []byte("test-secret-32bytes-long-or-more!"), TTL: -time.Second, CookieName: "throttle_session"})
	w := httptest.NewRecorder()
	_ = s.Issue(w, &Identity{UserID: 1})
	cookie := w.Result().Cookies()[0]
	req := httptest.NewRequest("GET", "/", nil)
	req.AddCookie(cookie)
	if _, err := s.Parse(req); err == nil {
		t.Fatal("expected error for expired token")
	}
}

func TestSession_RejectsTamperedToken(t *testing.T) {
	s := NewSessions(SessionConfig{Secret: []byte("test-secret-32bytes-long-or-more!"), TTL: time.Hour, CookieName: "throttle_session"})
	w := httptest.NewRecorder()
	_ = s.Issue(w, &Identity{UserID: 1})
	cookie := w.Result().Cookies()[0]
	cookie.Value = cookie.Value[:len(cookie.Value)-3] + "bad"
	req := httptest.NewRequest("GET", "/", nil)
	req.AddCookie(cookie)
	if _, err := s.Parse(req); err == nil {
		t.Fatal("expected error for tampered token")
	}
}

func TestSession_Clear(t *testing.T) {
	s := NewSessions(SessionConfig{Secret: []byte("test-secret-32bytes-long-or-more!"), TTL: time.Hour, CookieName: "throttle_session"})
	w := httptest.NewRecorder()
	s.Clear(w)
	c := w.Result().Cookies()[0]
	if c.MaxAge != -1 {
		t.Fatalf("clear cookie must have MaxAge=-1, got %d", c.MaxAge)
	}
}

var _ = http.SetCookie
```

- [ ] **Step 3: Implement**

Create `internal/gateway/auth/session.go`:

```go
package auth

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

type SessionConfig struct {
	Secret     []byte
	TTL        time.Duration
	CookieName string
	Domain     string
	Insecure   bool // dev only — emits non-Secure cookie
}

type Sessions struct {
	cfg SessionConfig
}

func NewSessions(cfg SessionConfig) *Sessions {
	if cfg.CookieName == "" {
		cfg.CookieName = "throttle_session"
	}
	if cfg.TTL == 0 {
		cfg.TTL = 30 * 24 * time.Hour
	}
	return &Sessions{cfg: cfg}
}

type sessionClaims struct {
	UserID      int64  `json:"uid"`
	GithubLogin string `json:"gh_login"`
	jwt.RegisteredClaims
}

func (s *Sessions) Issue(w http.ResponseWriter, id *Identity) error {
	now := time.Now()
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, sessionClaims{
		UserID:      id.UserID,
		GithubLogin: id.GithubLogin,
		RegisteredClaims: jwt.RegisteredClaims{
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(s.cfg.TTL)),
		},
	})
	signed, err := tok.SignedString(s.cfg.Secret)
	if err != nil {
		return fmt.Errorf("sign: %w", err)
	}
	http.SetCookie(w, &http.Cookie{
		Name:     s.cfg.CookieName,
		Value:    signed,
		Path:     "/",
		Domain:   s.cfg.Domain,
		HttpOnly: true,
		Secure:   !s.cfg.Insecure,
		SameSite: http.SameSiteLaxMode,
		Expires:  now.Add(s.cfg.TTL),
		MaxAge:   int(s.cfg.TTL.Seconds()),
	})
	return nil
}

func (s *Sessions) Parse(r *http.Request) (*Identity, error) {
	c, err := r.Cookie(s.cfg.CookieName)
	if err != nil {
		return nil, errors.New("no session cookie")
	}
	var claims sessionClaims
	tok, err := jwt.ParseWithClaims(c.Value, &claims, func(t *jwt.Token) (interface{}, error) {
		if t.Method != jwt.SigningMethodHS256 {
			return nil, fmt.Errorf("unexpected signing method")
		}
		return s.cfg.Secret, nil
	})
	if err != nil || !tok.Valid {
		return nil, fmt.Errorf("invalid session: %w", err)
	}
	return &Identity{UserID: claims.UserID, GithubLogin: claims.GithubLogin}, nil
}

func (s *Sessions) Clear(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     s.cfg.CookieName,
		Value:    "",
		Path:     "/",
		Domain:   s.cfg.Domain,
		HttpOnly: true,
		Secure:   !s.cfg.Insecure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}
```

- [ ] **Step 4: Run tests**

Run: `go test ./internal/gateway/auth/... -v`

Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/gateway/auth/session.go internal/gateway/auth/session_test.go go.mod go.sum
git commit -m "feat(gateway): JWT session cookies"
```

---

## Task 7: Auth middleware (API key + session)

**Files:**
- Create: `internal/gateway/auth/middleware.go`
- Create: `internal/gateway/auth/middleware_test.go`

- [ ] **Step 1: Define lookup interface and middleware**

Create `internal/gateway/auth/middleware.go`:

```go
package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"
)

type ctxKey int

const ctxKeyIdentity ctxKey = 1

func IdentityFrom(ctx context.Context) (*Identity, bool) {
	v, ok := ctx.Value(ctxKeyIdentity).(*Identity)
	return v, ok
}

// KeyLookup resolves a raw plain-text key into an Identity, or ErrInvalidKey.
type KeyLookup interface {
	Lookup(ctx context.Context, plain string) (*Identity, error)
}

var ErrInvalidKey = errors.New("invalid api key")

// APIKeyMiddleware reads `Authorization: Bearer ai_live_…` and attaches
// the resolved Identity to the request context.
func APIKeyMiddleware(lookup KeyLookup) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			plain := extractBearer(r.Header.Get("Authorization"))
			if plain == "" {
				writeJSONError(w, http.StatusUnauthorized, "missing api key")
				return
			}
			id, err := lookup.Lookup(r.Context(), plain)
			if err != nil {
				writeJSONError(w, http.StatusUnauthorized, "invalid api key")
				return
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKeyIdentity, id)))
		})
	}
}

// SessionMiddleware reads the session cookie. If absent or invalid, returns
// 401 (for /api/* dashboard endpoints).
func SessionMiddleware(s *Sessions) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id, err := s.Parse(r)
			if err != nil {
				writeJSONError(w, http.StatusUnauthorized, "not signed in")
				return
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKeyIdentity, id)))
		})
	}
}

func extractBearer(h string) string {
	const p = "Bearer "
	if !strings.HasPrefix(h, p) {
		return ""
	}
	return strings.TrimSpace(h[len(p):])
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(`{"error":"` + msg + `"}`))
}
```

- [ ] **Step 2: Write tests**

Create `internal/gateway/auth/middleware_test.go`:

```go
package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

type stubLookup struct {
	id  *Identity
	err error
}

func (s stubLookup) Lookup(ctx context.Context, plain string) (*Identity, error) {
	return s.id, s.err
}

func TestAPIKeyMiddleware_AcceptsValidKey(t *testing.T) {
	lookup := stubLookup{id: &Identity{UserID: 5}}
	h := APIKeyMiddleware(lookup)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, _ := IdentityFrom(r.Context())
		if id == nil || id.UserID != 5 {
			t.Errorf("identity not in context: %+v", id)
		}
		w.WriteHeader(204)
	}))
	req := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	req.Header.Set("Authorization", "Bearer ai_live_xxxxxxxxxxxxxxxxxxxxxxxxxx")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 204 {
		t.Fatalf("got %d", rec.Code)
	}
}

func TestAPIKeyMiddleware_RejectsMissingHeader(t *testing.T) {
	h := APIKeyMiddleware(stubLookup{})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Fatal("should not pass") }))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions", nil))
	if rec.Code != 401 {
		t.Fatalf("got %d", rec.Code)
	}
}

func TestAPIKeyMiddleware_RejectsInvalidKey(t *testing.T) {
	h := APIKeyMiddleware(stubLookup{err: ErrInvalidKey})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Fatal("should not pass") }))
	req := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	req.Header.Set("Authorization", "Bearer ai_live_zzz")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 401 {
		t.Fatalf("got %d", rec.Code)
	}
}

func TestSessionMiddleware_RoundTrip(t *testing.T) {
	s := NewSessions(SessionConfig{Secret: []byte("12345678901234567890123456789012"), TTL: time.Hour, Insecure: true})
	w := httptest.NewRecorder()
	_ = s.Issue(w, &Identity{UserID: 9, GithubLogin: "u"})
	cookie := w.Result().Cookies()[0]

	h := SessionMiddleware(s)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, _ := IdentityFrom(r.Context())
		if id == nil || id.UserID != 9 {
			t.Errorf("identity not in context")
		}
		w.WriteHeader(204)
	}))
	req := httptest.NewRequest("GET", "/api/me", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 204 {
		t.Fatalf("got %d", rec.Code)
	}
}
```

- [ ] **Step 3: Run tests**

Run: `go test ./internal/gateway/auth/... -v`

Expected: PASS.

- [ ] **Step 4: Commit**

```bash
git add internal/gateway/auth/middleware.go internal/gateway/auth/middleware_test.go
git commit -m "feat(gateway): API key and session middleware"
```

---

## Task 8: KeyLookup concrete implementation (auth resolver wired to Postgres + cache)

**Files:**
- Create: `internal/gateway/auth/resolver.go`

- [ ] **Step 1: Implement**

Create `internal/gateway/auth/resolver.go`:

```go
package auth

import (
	"context"
	"errors"
	"fmt"

	"github.com/habibalfauzan1/throttle/internal/store/postgres"
)

type Resolver struct {
	q     *postgres.Queries
	cache *Cache
}

func NewResolver(q *postgres.Queries, cache *Cache) *Resolver {
	return &Resolver{q: q, cache: cache}
}

func (r *Resolver) Lookup(ctx context.Context, plain string) (*Identity, error) {
	if _, err := ParsePlainKey(plain); err != nil {
		return nil, ErrInvalidKey
	}
	ph := PrefixHash(plain)
	if id, ok := r.cache.Get(ph); ok {
		return id, nil
	}
	rows, err := r.q.GetActiveKeysByPrefixHash(ctx, ph)
	if err != nil {
		return nil, fmt.Errorf("lookup: %w", err)
	}
	for _, row := range rows {
		if VerifyKey(plain, row.KeyHash) {
			id := &Identity{UserID: row.UserID, KeyID: row.ID, GithubLogin: row.GithubLogin}
			r.cache.Put(ph, id)
			return id, nil
		}
	}
	return nil, ErrInvalidKey
}

var _ = errors.New // import shield
```

- [ ] **Step 2: Build to verify**

Run: `go build ./...`

Expected: clean.

- [ ] **Step 3: Commit**

```bash
git add internal/gateway/auth/resolver.go
git commit -m "feat(gateway): API key resolver (cache → Postgres)"
```

---

## Task 9: GitHub OAuth handlers

**Files:**
- Create: `internal/gateway/oauth/github.go`
- Create: `internal/gateway/oauth/github_test.go`

- [ ] **Step 1: Add oauth2 dep**

Run: `go get golang.org/x/oauth2`

- [ ] **Step 2: Implement**

Create `internal/gateway/oauth/github.go`:

```go
package oauth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"golang.org/x/oauth2"
	githubendpoint "golang.org/x/oauth2/github"

	"github.com/habibalfauzan1/throttle/internal/gateway/auth"
	"github.com/habibalfauzan1/throttle/internal/store/postgres"
)

type GithubHandler struct {
	cfg      *oauth2.Config
	q        *postgres.Queries
	sessions *auth.Sessions
	stateCookieName string
}

type Config struct {
	ClientID     string
	ClientSecret string
	RedirectURL  string
}

func NewGithub(cfg Config, q *postgres.Queries, s *auth.Sessions) *GithubHandler {
	return &GithubHandler{
		cfg: &oauth2.Config{
			ClientID:     cfg.ClientID,
			ClientSecret: cfg.ClientSecret,
			RedirectURL:  cfg.RedirectURL,
			Scopes:       []string{"read:user"},
			Endpoint:     githubendpoint.Endpoint,
		},
		q:        q,
		sessions: s,
		stateCookieName: "throttle_oauth_state",
	}
}

func (h *GithubHandler) Start(w http.ResponseWriter, r *http.Request) {
	state := randHex(16)
	http.SetCookie(w, &http.Cookie{
		Name:     h.stateCookieName,
		Value:    state,
		Path:     "/",
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int((10 * time.Minute).Seconds()),
	})
	http.Redirect(w, r, h.cfg.AuthCodeURL(state), http.StatusFound)
}

func (h *GithubHandler) Callback(w http.ResponseWriter, r *http.Request) {
	stateCookie, err := r.Cookie(h.stateCookieName)
	if err != nil {
		http.Error(w, "missing state", http.StatusBadRequest)
		return
	}
	if r.URL.Query().Get("state") != stateCookie.Value {
		http.Error(w, "state mismatch", http.StatusBadRequest)
		return
	}
	tok, err := h.cfg.Exchange(r.Context(), r.URL.Query().Get("code"))
	if err != nil {
		http.Error(w, "oauth exchange failed", http.StatusBadGateway)
		return
	}
	gh, err := fetchGithubUser(r.Context(), tok)
	if err != nil {
		http.Error(w, "github fetch failed", http.StatusBadGateway)
		return
	}
	user, err := h.q.UpsertUser(r.Context(), postgres.UpsertUserParams{
		GithubID:    gh.ID,
		GithubLogin: gh.Login,
		AvatarUrl:   ptr(gh.AvatarURL),
	})
	if err != nil {
		http.Error(w, "db error", http.StatusInternalServerError)
		return
	}
	// Insert default quota assignments for new users (idempotent ON CONFLICT).
	for _, rule := range []string{"llm_spend_daily", "llm_spend_per_minute", "key_issuance_per_user"} {
		_ = h.q.AssignQuotaRule(r.Context(), postgres.AssignQuotaRuleParams{
			UserID:   user.ID,
			RuleName: rule,
		})
	}
	if err := h.sessions.Issue(w, &auth.Identity{UserID: user.ID, GithubLogin: user.GithubLogin}); err != nil {
		http.Error(w, "session error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/app", http.StatusFound)
}

func (h *GithubHandler) Logout(w http.ResponseWriter, r *http.Request) {
	h.sessions.Clear(w)
	w.WriteHeader(http.StatusNoContent)
}

type githubUser struct {
	ID        int64  `json:"id"`
	Login     string `json:"login"`
	AvatarURL string `json:"avatar_url"`
}

func fetchGithubUser(ctx context.Context, tok *oauth2.Token) (*githubUser, error) {
	req, _ := http.NewRequestWithContext(ctx, "GET", "https://api.github.com/user", nil)
	req.Header.Set("Authorization", "token "+tok.AccessToken)
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("github status %d", resp.StatusCode)
	}
	var u githubUser
	if err := json.NewDecoder(resp.Body).Decode(&u); err != nil {
		return nil, err
	}
	return &u, nil
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func ptr[T any](v T) *T { return &v }
```

- [ ] **Step 3: Write a test for state validation only**

We can't test the full OAuth roundtrip in unit tests; integration is manual. Create `internal/gateway/oauth/github_test.go`:

```go
package oauth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStart_SetsStateCookieAndRedirects(t *testing.T) {
	h := NewGithub(Config{ClientID: "abc", ClientSecret: "shh", RedirectURL: "https://x/cb"}, nil, nil)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/auth/github", nil)
	h.Start(rec, req)
	if rec.Code != http.StatusFound {
		t.Fatalf("want 302, got %d", rec.Code)
	}
	loc := rec.Header().Get("Location")
	if !strings.Contains(loc, "github.com/login/oauth/authorize") {
		t.Fatalf("unexpected location: %s", loc)
	}
	if !strings.Contains(loc, "client_id=abc") {
		t.Fatalf("missing client_id in: %s", loc)
	}
	if rec.Result().Cookies()[0].Name != "throttle_oauth_state" {
		t.Fatal("state cookie not set")
	}
}

func TestCallback_RejectsMissingState(t *testing.T) {
	h := NewGithub(Config{ClientID: "abc", ClientSecret: "shh", RedirectURL: "https://x/cb"}, nil, nil)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/auth/github/callback?code=x&state=y", nil)
	h.Callback(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("want 400, got %d", rec.Code)
	}
}

func TestCallback_RejectsStateMismatch(t *testing.T) {
	h := NewGithub(Config{ClientID: "abc", ClientSecret: "shh", RedirectURL: "https://x/cb"}, nil, nil)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/auth/github/callback?code=x&state=other", nil)
	req.AddCookie(&http.Cookie{Name: "throttle_oauth_state", Value: "mine"})
	h.Callback(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("want 400, got %d", rec.Code)
	}
}
```

- [ ] **Step 4: Run tests**

Run: `go test ./internal/gateway/oauth/... -v`

Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/gateway/oauth/ go.mod go.sum
git commit -m "feat(gateway): GitHub OAuth handlers + session issuance"
```

---

## Task 10: Stub server with `/v1/echo` to validate end-to-end auth

This is the demonstration milestone for Plan 2A. We stand up a minimal server that exposes:

- `GET /api/auth/github` → OAuth start
- `GET /api/auth/github/callback` → OAuth callback
- `POST /api/auth/logout`
- `GET /api/me` (session)
- `POST /api/keys` (session)
- `GET /api/keys` (session)
- `DELETE /api/keys/:id` (session)
- `POST /v1/echo` (api key) — returns the authenticated user, used to validate API key auth works

`/v1/chat/completions` is left for Plan 2D.

**Files:**
- Create: `internal/gateway/server/server.go`
- Create: `internal/gateway/server/api_keys.go`
- Create: `internal/gateway/server/me.go`
- Create: `internal/gateway/server/echo.go`
- Create: `cmd/gateway/main.go`

- [ ] **Step 1: Server scaffolding**

Create `internal/gateway/server/server.go`:

```go
package server

import (
	"net/http"

	"github.com/rs/zerolog"

	"github.com/habibalfauzan1/throttle/internal/gateway/auth"
	"github.com/habibalfauzan1/throttle/internal/gateway/oauth"
	"github.com/habibalfauzan1/throttle/internal/store/postgres"
)

type Server struct {
	DB        *postgres.DB
	Sessions  *auth.Sessions
	Resolver  *auth.Resolver
	GithubOA  *oauth.GithubHandler
	Logger    zerolog.Logger
}

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/auth/github", s.GithubOA.Start)
	mux.HandleFunc("GET /api/auth/github/callback", s.GithubOA.Callback)
	mux.HandleFunc("POST /api/auth/logout", s.GithubOA.Logout)

	sessionAuth := auth.SessionMiddleware(s.Sessions)
	mux.Handle("GET /api/me", sessionAuth(http.HandlerFunc(s.handleMe)))
	mux.Handle("POST /api/keys", sessionAuth(http.HandlerFunc(s.handleCreateKey)))
	mux.Handle("GET /api/keys", sessionAuth(http.HandlerFunc(s.handleListKeys)))
	mux.Handle("DELETE /api/keys/{id}", sessionAuth(http.HandlerFunc(s.handleRevokeKey)))

	apiKeyAuth := auth.APIKeyMiddleware(s.Resolver)
	mux.Handle("POST /v1/echo", apiKeyAuth(http.HandlerFunc(s.handleEcho)))

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	return mux
}
```

- [ ] **Step 2: /api/me, /api/keys, /v1/echo**

Create `internal/gateway/server/me.go`:

```go
package server

import (
	"encoding/json"
	"net/http"

	"github.com/habibalfauzan1/throttle/internal/gateway/auth"
)

type meResponse struct {
	UserID      int64  `json:"user_id"`
	GithubLogin string `json:"github_login"`
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	id, _ := auth.IdentityFrom(r.Context())
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(meResponse{UserID: id.UserID, GithubLogin: id.GithubLogin})
}
```

Create `internal/gateway/server/api_keys.go`:

```go
package server

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/habibalfauzan1/throttle/internal/gateway/auth"
	"github.com/habibalfauzan1/throttle/internal/store/postgres"
)

type createKeyRequest struct {
	Name string `json:"name"`
}

type createKeyResponse struct {
	ID        int64  `json:"id"`
	PlainOnce string `json:"plain"`
	Prefix    string `json:"prefix"`
	Last4     string `json:"last4"`
	Name      string `json:"name"`
}

func (s *Server) handleCreateKey(w http.ResponseWriter, r *http.Request) {
	id, _ := auth.IdentityFrom(r.Context())
	var req createKeyRequest
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.Name == "" {
		req.Name = "default"
	}
	gen, err := auth.GenerateKey()
	if err != nil {
		http.Error(w, "generate", http.StatusInternalServerError)
		return
	}
	row, err := s.DB.Queries.CreateAPIKey(r.Context(), postgres.CreateAPIKeyParams{
		UserID:     id.UserID,
		Name:       req.Name,
		KeyPrefix:  gen.Prefix,
		KeyLast4:   gen.Last4,
		KeyHash:    gen.Hash,
		PrefixHash: auth.PrefixHash(gen.Plain),
	})
	if err != nil {
		http.Error(w, "create", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(createKeyResponse{
		ID: row.ID, PlainOnce: gen.Plain, Prefix: gen.Prefix, Last4: gen.Last4, Name: row.Name,
	})
}

type keyListItem struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Prefix    string `json:"prefix"`
	Last4     string `json:"last4"`
	Revoked   bool   `json:"revoked"`
	CreatedAt string `json:"created_at"`
}

func (s *Server) handleListKeys(w http.ResponseWriter, r *http.Request) {
	id, _ := auth.IdentityFrom(r.Context())
	rows, err := s.DB.Queries.ListUserKeys(r.Context(), id.UserID)
	if err != nil {
		http.Error(w, "list", http.StatusInternalServerError)
		return
	}
	out := make([]keyListItem, 0, len(rows))
	for _, row := range rows {
		out = append(out, keyListItem{
			ID:        row.ID,
			Name:      row.Name,
			Prefix:    row.KeyPrefix,
			Last4:     row.KeyLast4,
			Revoked:   row.RevokedAt != nil,
			CreatedAt: row.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
		})
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"keys": out})
}

func (s *Server) handleRevokeKey(w http.ResponseWriter, r *http.Request) {
	id, _ := auth.IdentityFrom(r.Context())
	idStr := r.PathValue("id")
	keyID, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		http.Error(w, "bad id", http.StatusBadRequest)
		return
	}
	if err := s.DB.Queries.RevokeAPIKey(r.Context(), postgres.RevokeAPIKeyParams{ID: keyID, UserID: id.UserID}); err != nil {
		http.Error(w, "revoke", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
```

Create `internal/gateway/server/echo.go`:

```go
package server

import (
	"encoding/json"
	"net/http"

	"github.com/habibalfauzan1/throttle/internal/gateway/auth"
)

// handleEcho is a placeholder used to validate API-key auth wiring end-to-end
// during Plan 2A. It will be removed when /v1/chat/completions ships in Plan 2D.
func (s *Server) handleEcho(w http.ResponseWriter, r *http.Request) {
	id, _ := auth.IdentityFrom(r.Context())
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"user_id":      id.UserID,
		"key_id":       id.KeyID,
		"github_login": id.GithubLogin,
	})
}
```

- [ ] **Step 3: Wire main.go**

Create `cmd/gateway/main.go`:

```go
package main

import (
	"context"
	"flag"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/rs/zerolog"

	"github.com/habibalfauzan1/throttle/internal/gateway/auth"
	"github.com/habibalfauzan1/throttle/internal/gateway/oauth"
	"github.com/habibalfauzan1/throttle/internal/gateway/server"
	"github.com/habibalfauzan1/throttle/internal/store/postgres"
)

func mustEnv(k string) string {
	v := os.Getenv(k)
	if v == "" {
		panic("env " + k + " required")
	}
	return v
}

func main() {
	addr := flag.String("addr", ":8080", "HTTP listen addr")
	dbURL := flag.String("db", "postgres://throttle:throttle@localhost:5432/throttle?sslmode=disable", "Postgres URL")
	insecureCookies := flag.Bool("insecure-cookies", false, "emit non-Secure cookies (DEV ONLY)")
	flag.Parse()

	logger := zerolog.New(os.Stdout).With().Timestamp().Logger()

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	db, err := postgres.Open(ctx, postgres.Config{URL: *dbURL})
	if err != nil {
		logger.Fatal().Err(err).Msg("db open")
	}
	defer db.Close()

	cache := auth.NewCache(10000, 5*time.Minute)

	listener, err := postgres.NewListener(ctx, db.Pool, "api_keys_changed")
	if err != nil {
		logger.Fatal().Err(err).Msg("listener")
	}
	go func() {
		if err := cache.ListenInvalidations(ctx, listener); err != nil {
			logger.Error().Err(err).Msg("invalidation listener stopped")
		}
	}()

	sessions := auth.NewSessions(auth.SessionConfig{
		Secret:   []byte(mustEnv("SESSION_SECRET")),
		TTL:      30 * 24 * time.Hour,
		Insecure: *insecureCookies,
	})

	gh := oauth.NewGithub(oauth.Config{
		ClientID:     mustEnv("GITHUB_CLIENT_ID"),
		ClientSecret: mustEnv("GITHUB_CLIENT_SECRET"),
		RedirectURL:  mustEnv("GITHUB_REDIRECT_URL"),
	}, db.Queries, sessions)

	srv := &server.Server{
		DB:       db,
		Sessions: sessions,
		Resolver: auth.NewResolver(db.Queries, cache),
		GithubOA: gh,
		Logger:   logger,
	}

	httpSrv := &http.Server{
		Addr:              *addr,
		Handler:           srv.Routes(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		logger.Info().Str("addr", *addr).Msg("gateway listening")
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Fatal().Err(err).Msg("http")
		}
	}()

	<-ctx.Done()
	shutdownCtx, c2 := context.WithTimeout(context.Background(), 5*time.Second)
	defer c2()
	_ = httpSrv.Shutdown(shutdownCtx)
}
```

- [ ] **Step 4: Build**

Run: `go build ./cmd/gateway`

Expected: clean.

- [ ] **Step 5: Commit**

```bash
git add internal/gateway/server/ cmd/gateway/main.go
git commit -m "feat(gateway): server scaffolding, API-key + session routes, /v1/echo stub"
```

---

## Task 11: End-to-end smoke test (manual)

- [ ] **Step 1: Register a GitHub OAuth app**

Visit https://github.com/settings/applications/new

- Application name: `Throttle (dev)`
- Homepage URL: `http://localhost:8080`
- Authorization callback URL: `http://localhost:8080/api/auth/github/callback`

Copy the Client ID and Client Secret.

- [ ] **Step 2: Set env vars**

```bash
export SESSION_SECRET=$(openssl rand -hex 32)
export GITHUB_CLIENT_ID=Iv1.xxxxxxxxxxxxxxxx
export GITHUB_CLIENT_SECRET=xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx
export GITHUB_REDIRECT_URL=http://localhost:8080/api/auth/github/callback
```

- [ ] **Step 3: Run the gateway**

Run: `./bin/gateway -insecure-cookies` (or `go run ./cmd/gateway -insecure-cookies`)

Expected: `gateway listening addr=:8080`.

- [ ] **Step 4: Sign in via browser**

Open `http://localhost:8080/api/auth/github` in a browser. After GitHub consent, you should be redirected to `http://localhost:8080/app` (404 for now — dashboard ships in Plan 3, but the OAuth round-trip itself succeeded if the URL changed).

- [ ] **Step 5: Verify session cookie**

In the same browser session:

```
http://localhost:8080/api/me
```

Expected: `{"user_id":1,"github_login":"yourlogin"}`.

- [ ] **Step 6: Create an API key**

Browser DevTools console (or `curl` with the cookie copied out):

```javascript
fetch('/api/keys', {method:'POST', headers:{'content-type':'application/json'}, body:JSON.stringify({name:'laptop'})}).then(r=>r.json()).then(console.log)
```

Expected: response includes `plain: "ai_live_xxxxx..."`. **Save this value.**

- [ ] **Step 7: Use the API key against /v1/echo**

```bash
curl -s -X POST http://localhost:8080/v1/echo \
  -H "Authorization: Bearer ai_live_xxxxx..." \
  -H 'content-type: application/json' \
  -d '{}'
```

Expected: `{"user_id":1,"key_id":1,"github_login":"yourlogin"}`.

- [ ] **Step 8: Revoke the key and verify cache invalidation**

In the browser:

```javascript
fetch('/api/keys/1', {method:'DELETE'})
```

Then re-run the curl from Step 7. Within ~1 second (LISTEN/NOTIFY round-trip), the response becomes `{"error":"invalid api key"}` with status 401.

- [ ] **Step 9: Tag the milestone**

```bash
git tag v0.2.0-2A -m "Throttle 2A: auth foundation complete"
```

---

## Plan 2A complete. Sub-plans 2B–2E follow.

The remaining sub-plans are **scope-only** here. We expand each one into full task detail right before executing it. This avoids stale type signatures and lets each plan see the actual code that landed in the previous one.

---

# Plan 2B: Provider layer + estimation (≈8 tasks)

**Goal:** Three working provider adapters tested with captured fixture JSON; tiktoken-based pre-flight estimator; YAML pricing table; provider registry resolving `provider/model` strings.

**End state:** `go test ./internal/gateway/providers/...` exercises all three adapters' chat (non-streaming and streaming) translation. `estimate.Cost(model, messages, max_tokens)` returns a USD float using the loaded pricing table.

**Tasks (one-line each):**

1. Provider interface + shared types (ChatRequest, ChatResponse, Usage, StreamEvent)
2. YAML pricing loader + validation tests
3. Provider registry (`groq/llama-3.3-70b` → groq adapter + canonical model id)
4. Groq adapter — non-streaming, fixture-tested
5. Groq adapter — streaming SSE, fixture-tested
6. Together AI adapter (mostly identical to Groq; OpenAI-compatible)
7. Gemini adapter — schema translation in both directions, both modes
8. Estimator (tiktoken-go wrapper; clamps unknown models to a fallback encoding)

**Fixtures to capture before writing this plan in detail:**
- One real Groq chat completion response (non-streaming) and one stream
- One Together response (non-streaming) and one stream
- One Gemini `generateContent` response and one `streamGenerateContent` SSE

We capture these once with throwaway test scripts and commit them under `testdata/`. The provider tests then run offline against those fixtures.

---

# Plan 2C: Limiter client + reconcile queue + usage writer (≈5 tasks)

**Goal:** The integration plumbing between the gateway and (a) the Plan-1 limiter and (b) Postgres `usage_log`.

**End state:** Given a fake limiter HTTP server, `LimiterClient.Check` returns the right Decision. `ReconcileQueue` durably enqueues failed reconciles to BoltDB and drains them on the next `Flush()` cycle. `UsageWriter` writes rows to Postgres asynchronously without blocking callers.

**Tasks:**

1. LimiterClient (`Check`, `Reconcile`, `Quota`, `Health`) with timeouts, retries, fail-closed semantics on connection error
2. LimiterClient tests against an `httptest.Server`
3. ReconcileQueue (BoltDB-backed): `Enqueue(reservationID, actualCost)`, `Drain(ctx, client)`, periodic flush goroutine
4. ReconcileQueue tests (enqueue + simulated client retry + draining)
5. UsageWriter: bounded channel, goroutine pool, `WriteAsync(row)` never blocks, drops with metric on overflow

---

# Plan 2D: Chat completions endpoint (≈10 tasks)

**Goal:** `POST /v1/chat/completions` working end-to-end, both non-streaming and streaming, against all three providers, with limiter pre-flight + post-flight + usage_log.

**End state:** A real `curl` from a real client against a real Groq API key returns a real chat completion, and the limiter's bucket reflects the actual cost a few hundred ms later.

**Tasks:**

1. Request parsing + validation (OpenAI schema)
2. Cost estimation step (combines tiktoken + pricing + max_tokens)
3. Pre-flight: call LimiterClient.Check; on fail-closed deny, write usage_log status="denied" and return 429
4. Provider dispatch — non-streaming path
5. Provider dispatch — streaming path with SSE forwarding (`internal/gateway/stream/sse.go`)
6. Token tally aggregator that runs alongside the SSE forwarder
7. Post-flight: LimiterClient.Reconcile with actual cost; on error, enqueue to ReconcileQueue
8. usage_log async write
9. End-to-end test against a stub provider (no live API)
10. Manual smoke test against a real Groq key

---

# Plan 2E: Dashboard API + main wiring + deploy (≈6 tasks)

**Goal:** All `/api/*` endpoints the dashboard needs (`/api/usage`, `/api/quotas`, `/api/public/metrics`); production-shape Dockerfile; updated docker-compose with the gateway; observability (Prometheus metrics, OTel traces propagating through limiter).

**End state:** `docker compose up` brings up Redis + Postgres + limiter + gateway; the gateway is curlable; `GET /api/public/metrics` returns aggregated metrics queried from the gateway's own Prometheus state.

**Tasks:**

1. `GET /api/usage?range=24h|7d|30d` — daily aggregates from `GetUsageDailyForUser`
2. `GET /api/quotas` — proxies LimiterClient.Quota for each of the user's keys
3. `GET /api/public/metrics` — exposes the four anonymized aggregates from spec §8.2
4. Prometheus + OpenTelemetry wiring (server-side HTTP middleware that emits spans; trace context forwarded to limiter; limiter side updated to consume incoming trace headers — small change to Plan 1 limiter)
5. `Dockerfile.gateway` (distroless, multi-stage)
6. Update `docker-compose.dev.yml` to bring up the gateway with all required env vars; add `loadtest/k6_gateway.js`

---

## What is intentionally NOT in any of plan 2

These belong to Plan 3 (dashboard + deploy):

- React dashboard UI (any HTML/JS/TSX)
- Caddy front-proxy config
- Production deployment to the VPS
- Multi-region anything
- Email alerts / paid tiers / team accounts

---

## Self-review notes

**Spec coverage check** (gateway-relevant sections of the design spec):

| Spec § | Coverage |
|---|---|
| §5.2 Single-request data flow (10 steps) | Plan 2D tasks 3–8 ✓ |
| §7.1 Gateway API | Plan 2A (auth/keys), 2D (chat completions), 2E (dashboard endpoints) ✓ |
| §7.2 OpenAI compatibility | Plan 2D tasks 1, 4, 5 ✓ |
| §7.3 Provider abstraction | Plan 2B tasks 1, 4, 6, 7 ✓ |
| §7.4 Streaming | Plan 2D tasks 5, 6, 7 ✓ |
| §7.5 Auth (API keys, bcrypt, prefix index, in-memory cache, LISTEN/NOTIFY) | Plan 2A tasks 3, 4, 5, 8 ✓ |
| §7.6 Failure handling | Plan 2C task 1 (limiter unreachable = fail closed; explicit decision); Plan 2D task 7 (reconcile retry queue); Plan 2E (timeouts) ✓ |
| §9 Postgres schema | Plan 2A task 1 ✓ |
| §11.1 Provider adapter tests with fixtures | Plan 2B tasks 4, 5, 6, 7 ✓ |
| §11.1 Auth tests | Plan 2A tasks 3, 4, 6, 7 ✓ |

**Placeholder scan:** Sub-plans 2B–2E are intentionally scope-only and will be expanded at execution time. Plan 2A is fully detailed.

**Type consistency:** `Identity` defined once in Plan 2A task 4 used unchanged in tasks 6, 7, 8, 10 and downstream sub-plans. `KeyLookup` interface defined task 7, implemented task 8. `Notification` defined task 4, implemented task 5. Consistent.

**Caveat noted:** the Plan-1 limiter doesn't currently propagate OpenTelemetry headers (deferred from Plan 1 by design). Plan 2E task 4 adds OTel to the limiter at the same time as the gateway, ensuring end-to-end trace context from day one.
