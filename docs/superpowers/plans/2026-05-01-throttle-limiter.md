# Throttle Limiter Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build the standalone HTTP rate-limit service for Throttle: a Go binary that exposes `/v1/check`, `/v1/reconcile`, `/v1/quota/:key`, `/healthz`, `/metrics`, backed by Redis with Lua-atomic algorithms (token bucket, fixed window, sliding window log), with hot-reloadable YAML rule config and per-rule fail-open/fail-closed behavior.

**Architecture:** Single Go binary (`cmd/limiter`) serving HTTP. All state in Redis; no Postgres dependency. Each algorithm is a separate Lua script embedded via `//go:embed` and executed atomically. Reservations (UUID → reserved cost) live in Redis with per-rule TTL. YAML config watched via fsnotify and hot-swapped.

**Tech Stack:** Go 1.22+, Redis 7, `github.com/redis/go-redis/v9`, `github.com/google/uuid`, `github.com/prometheus/client_golang`, `github.com/rs/zerolog`, `gopkg.in/yaml.v3`, `github.com/fsnotify/fsnotify`, `github.com/alicebob/miniredis/v2` (test), `github.com/testcontainers/testcontainers-go` (integration test).

**Spec:** [docs/superpowers/specs/2026-05-01-throttle-design.md](../specs/2026-05-01-throttle-design.md)

---

## File Structure

Files this plan will create:

```
go.mod
go.sum
Makefile
.gitignore
.golangci.yml
cmd/limiter/main.go                                  # entrypoint, wires everything
config/rules.yaml                                    # rule definitions
internal/limiter/
  config/
    config.go                                        # YAML schema + loader
    config_test.go
    watcher.go                                       # fsnotify hot-reload
    watcher_test.go
  algorithms/
    algorithm.go                                     # Algorithm interface + types
    token_bucket.go
    token_bucket_test.go
    token_bucket_race_test.go                        # the race-condition test
    fixed_window.go
    fixed_window_test.go
    sliding_window.go
    sliding_window_test.go
  lua/
    token_bucket.lua
    fixed_window.lua
    sliding_window.lua
    embed.go                                         # //go:embed glue
  reservation/
    reservation.go                                   # Reserve/Reconcile in Redis
    reservation_test.go
  server/
    server.go                                        # HTTP handlers
    server_test.go
    middleware.go                                    # logging, recovery, request-id
  redis/
    client.go                                        # Redis wrapper
  observability/
    metrics.go                                       # Prometheus
    logging.go                                       # zerolog
.github/workflows/ci.yml
deploy/Dockerfile.limiter
deploy/docker-compose.dev.yml
```

Each algorithm is one Go file + one Lua file + one test file. Server, config, reservation, and observability each own their concern. No file should exceed ~300 lines.

---

## Task 1: Project bootstrap

**Files:**
- Create: `go.mod`
- Create: `.gitignore`
- Create: `Makefile`
- Create: `.golangci.yml`
- Create: `README.md` (skeleton only)

- [ ] **Step 1: Initialize Go module**

Run: `go mod init github.com/habibalfauzan1/throttle`

Expected: `go.mod` file with single `module` and `go` directive.

- [ ] **Step 2: Create .gitignore**

Create `.gitignore`:

```
# Binaries
/bin/
/dist/
*.exe

# Test artifacts
/coverage.out
/coverage.html

# IDE
.idea/
.vscode/

# OS
.DS_Store
Thumbs.db

# Local config
.env
.env.local
config/local.yaml

# Docker volumes
/data/
```

- [ ] **Step 3: Create Makefile**

Create `Makefile`:

```makefile
.PHONY: dev test test-race test-integration build lint fmt clean

GO ?= go

dev:
	docker compose -f deploy/docker-compose.dev.yml up

test:
	$(GO) test ./...

test-race:
	$(GO) test -race ./...

test-integration:
	$(GO) test -tags=integration ./...

build:
	$(GO) build -o bin/limiter ./cmd/limiter

lint:
	golangci-lint run

fmt:
	$(GO) fmt ./...
	$(GO) vet ./...

clean:
	rm -rf bin/ coverage.out coverage.html
```

- [ ] **Step 4: Create golangci-lint config**

Create `.golangci.yml`:

```yaml
run:
  timeout: 3m

linters:
  enable:
    - errcheck
    - gosimple
    - govet
    - ineffassign
    - staticcheck
    - unused
    - gofmt
    - goimports
    - misspell
    - unparam
    - unconvert

issues:
  exclude-rules:
    - path: _test\.go
      linters:
        - unparam
```

- [ ] **Step 5: Create README skeleton**

Create `README.md`:

```markdown
# Throttle

Self-hosted, multi-provider AI gateway with a standalone rate-limit service in front of it.

> **Status:** Under construction. See [design spec](docs/superpowers/specs/2026-05-01-throttle-design.md).

## Components

- **limiter** — standalone HTTP rate-limit service (this is what's being built first)
- **gateway** — OpenAI-compatible LLM gateway (TBD)
- **dashboard** — React SPA (TBD)

## Quick start

TBD

## Architecture

TBD

## Benchmarks

TBD
```

- [ ] **Step 6: Verify Go toolchain works**

Run: `go version && go build ./...`

Expected: Go version printed; no build output (no .go files yet, no error).

- [ ] **Step 7: Commit**

```bash
git init
git add .gitignore Makefile .golangci.yml README.md go.mod
git commit -m "chore: bootstrap Go module and toolchain config"
```

---

## Task 2: Redis client wrapper

**Files:**
- Create: `internal/limiter/redis/client.go`

This is a thin wrapper that lets us swap real Redis for `miniredis` in tests by passing in a `redis.UniversalClient`. No tests for the wrapper itself — it's tested via the algorithm tests.

- [ ] **Step 1: Add go-redis dependency**

Run: `go get github.com/redis/go-redis/v9`

Expected: `go.mod` updated.

- [ ] **Step 2: Create the client wrapper**

Create `internal/limiter/redis/client.go`:

```go
package redis

import (
	"context"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

type Config struct {
	Addr     string        `yaml:"addr"`
	Password string        `yaml:"password"`
	DB       int           `yaml:"db"`
	Timeout  time.Duration `yaml:"timeout"`
}

func New(cfg Config) (*redis.Client, error) {
	if cfg.Timeout == 0 {
		cfg.Timeout = 200 * time.Millisecond
	}
	c := redis.NewClient(&redis.Options{
		Addr:         cfg.Addr,
		Password:     cfg.Password,
		DB:           cfg.DB,
		DialTimeout:  cfg.Timeout,
		ReadTimeout:  cfg.Timeout,
		WriteTimeout: cfg.Timeout,
	})
	ctx, cancel := context.WithTimeout(context.Background(), cfg.Timeout)
	defer cancel()
	if err := c.Ping(ctx).Err(); err != nil {
		return nil, fmt.Errorf("redis ping: %w", err)
	}
	return c, nil
}
```

- [ ] **Step 3: Build to verify**

Run: `go build ./...`

Expected: no errors.

- [ ] **Step 4: Commit**

```bash
git add internal/limiter/redis/client.go go.mod go.sum
git commit -m "feat(limiter): add Redis client wrapper"
```

---

## Task 3: Lua script embedding

**Files:**
- Create: `internal/limiter/lua/embed.go`
- Create: `internal/limiter/lua/token_bucket.lua` (placeholder; real content in Task 5)
- Create: `internal/limiter/lua/fixed_window.lua` (placeholder)
- Create: `internal/limiter/lua/sliding_window.lua` (placeholder)

- [ ] **Step 1: Create placeholder Lua files**

Create `internal/limiter/lua/token_bucket.lua`:

```lua
-- token_bucket.lua: implemented in Task 5
return {1, 0, 0}
```

Create `internal/limiter/lua/fixed_window.lua`:

```lua
-- fixed_window.lua: implemented in Task 6
return {1, 0, 0}
```

Create `internal/limiter/lua/sliding_window.lua`:

```lua
-- sliding_window.lua: implemented in Task 7
return {1, 0, 0}
```

- [ ] **Step 2: Create the embed glue**

Create `internal/limiter/lua/embed.go`:

```go
package lua

import (
	_ "embed"

	"github.com/redis/go-redis/v9"
)

//go:embed token_bucket.lua
var tokenBucketSrc string

//go:embed fixed_window.lua
var fixedWindowSrc string

//go:embed sliding_window.lua
var slidingWindowSrc string

var (
	TokenBucket   = redis.NewScript(tokenBucketSrc)
	FixedWindow   = redis.NewScript(fixedWindowSrc)
	SlidingWindow = redis.NewScript(slidingWindowSrc)
)
```

- [ ] **Step 3: Build to verify embed works**

Run: `go build ./...`

Expected: no errors.

- [ ] **Step 4: Commit**

```bash
git add internal/limiter/lua/
git commit -m "feat(limiter): scaffold Lua script embedding"
```

---

## Task 4: Algorithm interface and shared types

**Files:**
- Create: `internal/limiter/algorithms/algorithm.go`

- [ ] **Step 1: Define the interface and types**

Create `internal/limiter/algorithms/algorithm.go`:

```go
package algorithms

import (
	"context"
	"errors"
	"time"
)

var ErrUnknownAlgorithm = errors.New("unknown algorithm")

// Decision is the result of a rate-limit check.
type Decision struct {
	Allowed   bool
	Remaining float64
	ResetAt   time.Time
}

// Algorithm is the interface every rate-limit algorithm satisfies.
// Implementations must be safe for concurrent use.
type Algorithm interface {
	// Name returns the algorithm's stable identifier (e.g., "token_bucket").
	Name() string

	// Check atomically checks and decrements the bucket for `key` by `cost`.
	// Returns Allowed=false if the cost would exceed capacity.
	Check(ctx context.Context, key string, cost float64) (Decision, error)

	// Adjust atomically adds `delta` to the bucket. Negative delta refunds.
	// Used for reconciliation. May leave the bucket negative; that is intentional.
	Adjust(ctx context.Context, key string, delta float64) error

	// Quota returns the current remaining and reset_at without modifying state.
	Quota(ctx context.Context, key string) (Decision, error)
}
```

- [ ] **Step 2: Build to verify**

Run: `go build ./...`

Expected: no errors.

- [ ] **Step 3: Commit**

```bash
git add internal/limiter/algorithms/algorithm.go
git commit -m "feat(limiter): define Algorithm interface"
```

---

## Task 5: Token bucket algorithm

This is the showpiece algorithm. Float costs, atomic Lua, refill-on-read, returns reservation context.

**Files:**
- Modify: `internal/limiter/lua/token_bucket.lua`
- Create: `internal/limiter/algorithms/token_bucket.go`
- Create: `internal/limiter/algorithms/token_bucket_test.go`

- [ ] **Step 1: Add miniredis test dependency**

Run: `go get github.com/alicebob/miniredis/v2`

Expected: `go.mod` updated.

- [ ] **Step 2: Write the failing test**

Create `internal/limiter/algorithms/token_bucket_test.go`:

```go
package algorithms

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func newTestBucket(t *testing.T, capacity, refillPerSec float64) (*TokenBucket, *miniredis.Miniredis) {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	tb := NewTokenBucket(rdb, TokenBucketParams{
		Capacity:       capacity,
		RefillPerSec:   refillPerSec,
		KeyPrefix:      "tb:test",
	})
	return tb, mr
}

func TestTokenBucket_Name(t *testing.T) {
	tb, _ := newTestBucket(t, 10, 1)
	if tb.Name() != "token_bucket" {
		t.Fatalf("want token_bucket, got %s", tb.Name())
	}
}

func TestTokenBucket_AllowsWithinCapacity(t *testing.T) {
	tb, _ := newTestBucket(t, 10, 0)
	ctx := context.Background()

	d, err := tb.Check(ctx, "k", 3)
	if err != nil {
		t.Fatal(err)
	}
	if !d.Allowed {
		t.Fatal("want allowed")
	}
	if d.Remaining != 7 {
		t.Fatalf("want remaining=7, got %v", d.Remaining)
	}
}

func TestTokenBucket_DeniesWhenExceedsCapacity(t *testing.T) {
	tb, _ := newTestBucket(t, 10, 0)
	ctx := context.Background()

	_, _ = tb.Check(ctx, "k", 7)
	d, err := tb.Check(ctx, "k", 5)
	if err != nil {
		t.Fatal(err)
	}
	if d.Allowed {
		t.Fatal("want denied")
	}
	if d.Remaining != 3 {
		t.Fatalf("want remaining=3, got %v", d.Remaining)
	}
}

func TestTokenBucket_FractionalCost(t *testing.T) {
	tb, _ := newTestBucket(t, 1.0, 0)
	ctx := context.Background()

	d, err := tb.Check(ctx, "k", 0.05)
	if err != nil {
		t.Fatal(err)
	}
	if !d.Allowed {
		t.Fatal("want allowed")
	}
	if approxEq(d.Remaining, 0.95) == false {
		t.Fatalf("want remaining≈0.95, got %v", d.Remaining)
	}
}

func TestTokenBucket_ZeroCostIsAllowedAndDoesNotMutate(t *testing.T) {
	tb, _ := newTestBucket(t, 10, 0)
	ctx := context.Background()

	_, _ = tb.Check(ctx, "k", 4)
	d, err := tb.Check(ctx, "k", 0)
	if err != nil {
		t.Fatal(err)
	}
	if !d.Allowed || d.Remaining != 6 {
		t.Fatalf("want allowed remaining=6, got %+v", d)
	}
}

func TestTokenBucket_RefillsOverTime(t *testing.T) {
	tb, mr := newTestBucket(t, 10, 1) // 1 token/sec
	ctx := context.Background()

	_, _ = tb.Check(ctx, "k", 10) // empty
	mr.FastForward(5 * time.Second)
	d, err := tb.Check(ctx, "k", 0)
	if err != nil {
		t.Fatal(err)
	}
	if !approxEq(d.Remaining, 5) {
		t.Fatalf("want remaining≈5 after 5s refill, got %v", d.Remaining)
	}
}

func TestTokenBucket_RefillCapsAtCapacity(t *testing.T) {
	tb, mr := newTestBucket(t, 10, 1)
	ctx := context.Background()

	_, _ = tb.Check(ctx, "k", 1)
	mr.FastForward(1 * time.Hour)
	d, _ := tb.Check(ctx, "k", 0)
	if d.Remaining != 10 {
		t.Fatalf("want remaining=10 (capped), got %v", d.Remaining)
	}
}

func TestTokenBucket_Adjust_RefundsOnNegativeDelta(t *testing.T) {
	tb, _ := newTestBucket(t, 10, 0)
	ctx := context.Background()

	_, _ = tb.Check(ctx, "k", 5)
	if err := tb.Adjust(ctx, "k", -2); err != nil {
		t.Fatal(err)
	}
	d, _ := tb.Check(ctx, "k", 0)
	if d.Remaining != 7 {
		t.Fatalf("want remaining=7 after refund, got %v", d.Remaining)
	}
}

func TestTokenBucket_Adjust_AllowsNegativeBalance(t *testing.T) {
	tb, _ := newTestBucket(t, 10, 0)
	ctx := context.Background()

	_, _ = tb.Check(ctx, "k", 5)
	// Over-debit beyond what is left.
	if err := tb.Adjust(ctx, "k", 10); err != nil {
		t.Fatal(err)
	}
	d, _ := tb.Check(ctx, "k", 0)
	if d.Remaining != -5 {
		t.Fatalf("want remaining=-5 (negative allowed), got %v", d.Remaining)
	}
}

func approxEq(a, b float64) bool {
	d := a - b
	if d < 0 {
		d = -d
	}
	return d < 1e-9
}
```

- [ ] **Step 3: Run test to verify it fails**

Run: `go test ./internal/limiter/algorithms/...`

Expected: FAIL — `undefined: TokenBucket`, `undefined: NewTokenBucket`, etc.

- [ ] **Step 4: Implement the Lua script**

Replace `internal/limiter/lua/token_bucket.lua` with:

```lua
-- KEYS[1] = bucket key (stores hash: tokens, last_refill_ms)
-- ARGV[1] = capacity (float)
-- ARGV[2] = refill_per_sec (float)
-- ARGV[3] = cost (float)
-- ARGV[4] = now_ms (integer)
-- ARGV[5] = mode: "check" or "adjust"
-- ARGV[6] = adjust_delta (float, only when mode=adjust)
-- Returns: { allowed (0/1), remaining (string-float), reset_at_ms (integer) }

local key          = KEYS[1]
local capacity     = tonumber(ARGV[1])
local refill       = tonumber(ARGV[2])
local cost         = tonumber(ARGV[3])
local now_ms       = tonumber(ARGV[4])
local mode         = ARGV[5]
local adjust_delta = tonumber(ARGV[6] or "0")

local data = redis.call("HMGET", key, "tokens", "last_refill_ms")
local tokens         = tonumber(data[1])
local last_refill_ms = tonumber(data[2])

if tokens == nil then
  tokens = capacity
  last_refill_ms = now_ms
end

-- Refill (only positive — never above capacity).
if refill > 0 and now_ms > last_refill_ms then
  local elapsed = (now_ms - last_refill_ms) / 1000.0
  local refilled = tokens + elapsed * refill
  if refilled > capacity then
    refilled = capacity
  end
  tokens = refilled
  last_refill_ms = now_ms
end

local allowed = 0
if mode == "check" then
  if cost <= tokens then
    tokens = tokens - cost
    allowed = 1
  end
elseif mode == "adjust" then
  tokens = tokens - adjust_delta
  allowed = 1
end

redis.call("HMSET", key, "tokens", tostring(tokens), "last_refill_ms", tostring(last_refill_ms))
-- TTL: time to fully refill from empty, plus 1h slack. Min 1h.
local ttl = 3600
if refill > 0 then
  local refill_time = math.ceil(capacity / refill)
  if refill_time + 3600 > ttl then
    ttl = refill_time + 3600
  end
end
redis.call("EXPIRE", key, ttl)

-- reset_at_ms: when tokens >= capacity (only meaningful if refilling)
local reset_at_ms = now_ms
if refill > 0 and tokens < capacity then
  local need = capacity - tokens
  reset_at_ms = now_ms + math.ceil((need / refill) * 1000)
end

return { allowed, tostring(tokens), reset_at_ms }
```

- [ ] **Step 5: Implement TokenBucket**

Create `internal/limiter/algorithms/token_bucket.go`:

```go
package algorithms

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/habibalfauzan1/throttle/internal/limiter/lua"
)

type TokenBucketParams struct {
	Capacity     float64
	RefillPerSec float64
	KeyPrefix    string // e.g., "tb:llm_spend_daily"
}

type TokenBucket struct {
	rdb    redis.Scripter
	params TokenBucketParams
	now    func() time.Time
}

func NewTokenBucket(rdb redis.Scripter, params TokenBucketParams) *TokenBucket {
	return &TokenBucket{rdb: rdb, params: params, now: time.Now}
}

func (t *TokenBucket) Name() string { return "token_bucket" }

func (t *TokenBucket) bucketKey(k string) string {
	return t.params.KeyPrefix + ":" + k
}

func (t *TokenBucket) eval(ctx context.Context, key string, mode string, cost, adjustDelta float64) (Decision, error) {
	nowMs := t.now().UnixMilli()
	res, err := lua.TokenBucket.Run(ctx, t.rdb,
		[]string{t.bucketKey(key)},
		t.params.Capacity, t.params.RefillPerSec, cost, nowMs, mode, adjustDelta,
	).Slice()
	if err != nil {
		return Decision{}, fmt.Errorf("token_bucket eval: %w", err)
	}
	return parseTokenBucketResult(res)
}

func parseTokenBucketResult(res []interface{}) (Decision, error) {
	if len(res) != 3 {
		return Decision{}, fmt.Errorf("unexpected lua result length: %d", len(res))
	}
	allowedI, ok := res[0].(int64)
	if !ok {
		return Decision{}, fmt.Errorf("unexpected allowed type: %T", res[0])
	}
	remStr, ok := res[1].(string)
	if !ok {
		return Decision{}, fmt.Errorf("unexpected remaining type: %T", res[1])
	}
	remaining, err := strconv.ParseFloat(remStr, 64)
	if err != nil {
		return Decision{}, fmt.Errorf("parse remaining: %w", err)
	}
	resetMs, ok := res[2].(int64)
	if !ok {
		return Decision{}, fmt.Errorf("unexpected reset type: %T", res[2])
	}
	return Decision{
		Allowed:   allowedI == 1,
		Remaining: remaining,
		ResetAt:   time.UnixMilli(resetMs),
	}, nil
}

func (t *TokenBucket) Check(ctx context.Context, key string, cost float64) (Decision, error) {
	return t.eval(ctx, key, "check", cost, 0)
}

func (t *TokenBucket) Adjust(ctx context.Context, key string, delta float64) error {
	_, err := t.eval(ctx, key, "adjust", 0, delta)
	return err
}

func (t *TokenBucket) Quota(ctx context.Context, key string) (Decision, error) {
	return t.eval(ctx, key, "check", 0, 0)
}
```

- [ ] **Step 6: Run tests to verify they pass**

Run: `go test ./internal/limiter/algorithms/... -v -run TokenBucket`

Expected: PASS for all 9 tests.

- [ ] **Step 7: Commit**

```bash
git add internal/limiter/lua/token_bucket.lua internal/limiter/algorithms/token_bucket.go internal/limiter/algorithms/token_bucket_test.go go.mod go.sum
git commit -m "feat(limiter): implement token bucket with atomic Lua"
```

---

## Task 6: Token bucket race-condition test (the load-bearing one)

**Files:**
- Create: `internal/limiter/algorithms/token_bucket_race_test.go`

This test exists separately because it's the test pointed at in interviews. It must always pass under `-race`.

- [ ] **Step 1: Write the race test**

Create `internal/limiter/algorithms/token_bucket_race_test.go`:

```go
package algorithms

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

// TestTokenBucket_NoOverAllocateUnderConcurrency starts many goroutines that
// hammer a shared bucket. The invariant: sum(allowed_cost) must never exceed
// capacity. Refill is zero so there is a single fixed budget.
func TestTokenBucket_NoOverAllocateUnderConcurrency(t *testing.T) {
	const (
		capacity     = 1000.0
		costPerCall  = 1.0
		goroutines   = 200
		callsPerGoro = 20 // 200*20=4000 attempts; only 1000 should succeed
	)

	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	tb := NewTokenBucket(rdb, TokenBucketParams{
		Capacity:     capacity,
		RefillPerSec: 0,
		KeyPrefix:    "tb:race",
	})

	var allowed atomic.Int64
	var wg sync.WaitGroup
	ctx := context.Background()

	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < callsPerGoro; i++ {
				d, err := tb.Check(ctx, "shared", costPerCall)
				if err != nil {
					t.Errorf("check error: %v", err)
					return
				}
				if d.Allowed {
					allowed.Add(1)
				}
			}
		}()
	}
	wg.Wait()

	got := allowed.Load()
	if float64(got)*costPerCall > capacity {
		t.Fatalf("over-allocated: %d allowed × %v cost > %v capacity", got, costPerCall, capacity)
	}
	if got != int64(capacity/costPerCall) {
		t.Fatalf("expected exactly %v allowed, got %d", capacity/costPerCall, got)
	}
}
```

- [ ] **Step 2: Run with race detector**

Run: `go test -race ./internal/limiter/algorithms/... -run NoOverAllocate -count=10`

Expected: PASS 10 times in a row. No race detector warnings.

- [ ] **Step 3: Commit**

```bash
git add internal/limiter/algorithms/token_bucket_race_test.go
git commit -m "test(limiter): add token bucket race-condition test"
```

---

## Task 7: Fixed window algorithm

**Files:**
- Modify: `internal/limiter/lua/fixed_window.lua`
- Create: `internal/limiter/algorithms/fixed_window.go`
- Create: `internal/limiter/algorithms/fixed_window_test.go`

Used for signup-per-IP and key-issuance-per-user. Integer counters (max requests in a window). Adjust is a no-op since these rules don't reconcile.

- [ ] **Step 1: Write the failing test**

Create `internal/limiter/algorithms/fixed_window_test.go`:

```go
package algorithms

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func newTestFixedWindow(t *testing.T, max int64, windowSec int64) (*FixedWindow, *miniredis.Miniredis) {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	fw := NewFixedWindow(rdb, FixedWindowParams{
		Max:           max,
		WindowSeconds: windowSec,
		KeyPrefix:     "fw:test",
	})
	return fw, mr
}

func TestFixedWindow_Name(t *testing.T) {
	fw, _ := newTestFixedWindow(t, 5, 60)
	if fw.Name() != "fixed_window" {
		t.Fatalf("want fixed_window, got %s", fw.Name())
	}
}

func TestFixedWindow_AllowsUpToMax(t *testing.T) {
	fw, _ := newTestFixedWindow(t, 3, 60)
	ctx := context.Background()
	for i := 1; i <= 3; i++ {
		d, err := fw.Check(ctx, "k", 1)
		if err != nil {
			t.Fatal(err)
		}
		if !d.Allowed {
			t.Fatalf("call %d should be allowed", i)
		}
	}
	d, _ := fw.Check(ctx, "k", 1)
	if d.Allowed {
		t.Fatal("4th call should be denied")
	}
}

func TestFixedWindow_ResetsAfterWindow(t *testing.T) {
	fw, mr := newTestFixedWindow(t, 2, 60)
	ctx := context.Background()
	_, _ = fw.Check(ctx, "k", 1)
	_, _ = fw.Check(ctx, "k", 1)
	d, _ := fw.Check(ctx, "k", 1)
	if d.Allowed {
		t.Fatal("expected denial before window reset")
	}
	mr.FastForward(61 * time.Second)
	d, _ = fw.Check(ctx, "k", 1)
	if !d.Allowed {
		t.Fatal("expected allow after window reset")
	}
}

func TestFixedWindow_AdjustIsNoOp(t *testing.T) {
	fw, _ := newTestFixedWindow(t, 10, 60)
	ctx := context.Background()
	_, _ = fw.Check(ctx, "k", 3)
	if err := fw.Adjust(ctx, "k", -1); err != nil {
		t.Fatal(err)
	}
	d, _ := fw.Quota(ctx, "k")
	if d.Remaining != 7 {
		t.Fatalf("Adjust must not change state; want remaining=7, got %v", d.Remaining)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/limiter/algorithms/... -run FixedWindow`

Expected: FAIL — undefined types.

- [ ] **Step 3: Implement the Lua script**

Replace `internal/limiter/lua/fixed_window.lua` with:

```lua
-- KEYS[1] = counter key
-- ARGV[1] = max (integer, as string)
-- ARGV[2] = window_seconds (integer)
-- ARGV[3] = cost (integer; usually 1)
-- ARGV[4] = mode: "check" or "quota"
-- Returns: { allowed (0/1), remaining (string-int), reset_at_ms (integer) }

local key       = KEYS[1]
local max       = tonumber(ARGV[1])
local window_s  = tonumber(ARGV[2])
local cost      = tonumber(ARGV[3])
local mode      = ARGV[4]

local current = tonumber(redis.call("GET", key)) or 0
local ttl_ms = redis.call("PTTL", key)
if ttl_ms < 0 then
  ttl_ms = window_s * 1000
end

local allowed = 0
if mode == "check" then
  if current + cost <= max then
    current = redis.call("INCRBY", key, cost)
    if redis.call("PTTL", key) < 0 then
      redis.call("EXPIRE", key, window_s)
      ttl_ms = window_s * 1000
    end
    allowed = 1
  end
elseif mode == "quota" then
  allowed = 1
end

local now_ms = redis.call("TIME")
local reset_at_ms = (tonumber(now_ms[1]) * 1000 + math.floor(tonumber(now_ms[2]) / 1000)) + ttl_ms
local remaining = max - current
if remaining < 0 then remaining = 0 end

return { allowed, tostring(remaining), reset_at_ms }
```

- [ ] **Step 4: Implement FixedWindow**

Create `internal/limiter/algorithms/fixed_window.go`:

```go
package algorithms

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/habibalfauzan1/throttle/internal/limiter/lua"
)

type FixedWindowParams struct {
	Max           int64
	WindowSeconds int64
	KeyPrefix     string
}

type FixedWindow struct {
	rdb    redis.Scripter
	params FixedWindowParams
}

func NewFixedWindow(rdb redis.Scripter, params FixedWindowParams) *FixedWindow {
	return &FixedWindow{rdb: rdb, params: params}
}

func (f *FixedWindow) Name() string { return "fixed_window" }

func (f *FixedWindow) bucketKey(k string) string {
	return f.params.KeyPrefix + ":" + k
}

func (f *FixedWindow) eval(ctx context.Context, key, mode string, cost int64) (Decision, error) {
	res, err := lua.FixedWindow.Run(ctx, f.rdb,
		[]string{f.bucketKey(key)},
		f.params.Max, f.params.WindowSeconds, cost, mode,
	).Slice()
	if err != nil {
		return Decision{}, fmt.Errorf("fixed_window eval: %w", err)
	}
	return parseFixedWindowResult(res)
}

func parseFixedWindowResult(res []interface{}) (Decision, error) {
	if len(res) != 3 {
		return Decision{}, fmt.Errorf("unexpected lua result length: %d", len(res))
	}
	allowedI, _ := res[0].(int64)
	remStr, _ := res[1].(string)
	rem, err := strconv.ParseFloat(remStr, 64)
	if err != nil {
		return Decision{}, err
	}
	resetMs, _ := res[2].(int64)
	return Decision{
		Allowed:   allowedI == 1,
		Remaining: rem,
		ResetAt:   time.UnixMilli(resetMs),
	}, nil
}

// Check uses an integer cost (rounded up). Sub-1 costs are clamped to 1.
func (f *FixedWindow) Check(ctx context.Context, key string, cost float64) (Decision, error) {
	c := int64(cost)
	if c < 1 {
		c = 1
	}
	return f.eval(ctx, key, "check", c)
}

// Adjust is a no-op for fixed window; rules using it never reconcile.
func (f *FixedWindow) Adjust(ctx context.Context, key string, delta float64) error {
	return nil
}

func (f *FixedWindow) Quota(ctx context.Context, key string) (Decision, error) {
	return f.eval(ctx, key, "quota", 0)
}
```

- [ ] **Step 5: Run tests to verify they pass**

Run: `go test ./internal/limiter/algorithms/... -run FixedWindow -v`

Expected: PASS for all 4 tests.

- [ ] **Step 6: Commit**

```bash
git add internal/limiter/lua/fixed_window.lua internal/limiter/algorithms/fixed_window.go internal/limiter/algorithms/fixed_window_test.go
git commit -m "feat(limiter): implement fixed window algorithm"
```

---

## Task 8: Sliding window log algorithm

**Files:**
- Modify: `internal/limiter/lua/sliding_window.lua`
- Create: `internal/limiter/algorithms/sliding_window.go`
- Create: `internal/limiter/algorithms/sliding_window_test.go`

Used for anomaly detection. Stores per-event timestamps in a Redis sorted set, evicts entries older than the window.

- [ ] **Step 1: Write the failing test**

Create `internal/limiter/algorithms/sliding_window_test.go`:

```go
package algorithms

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func newTestSlidingWindow(t *testing.T, max int64, windowSec int64) (*SlidingWindow, *miniredis.Miniredis) {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	sw := NewSlidingWindow(rdb, SlidingWindowParams{
		Max:           max,
		WindowSeconds: windowSec,
		KeyPrefix:     "sw:test",
	})
	return sw, mr
}

func TestSlidingWindow_Name(t *testing.T) {
	sw, _ := newTestSlidingWindow(t, 5, 60)
	if sw.Name() != "sliding_window" {
		t.Fatal("want sliding_window")
	}
}

func TestSlidingWindow_AllowsUpToMax(t *testing.T) {
	sw, _ := newTestSlidingWindow(t, 3, 60)
	ctx := context.Background()
	for i := 1; i <= 3; i++ {
		d, _ := sw.Check(ctx, "k", 1)
		if !d.Allowed {
			t.Fatalf("call %d should be allowed", i)
		}
	}
	d, _ := sw.Check(ctx, "k", 1)
	if d.Allowed {
		t.Fatal("4th call should be denied")
	}
}

func TestSlidingWindow_EvictsOldEntries(t *testing.T) {
	sw, mr := newTestSlidingWindow(t, 2, 10)
	ctx := context.Background()
	_, _ = sw.Check(ctx, "k", 1)
	_, _ = sw.Check(ctx, "k", 1)
	d, _ := sw.Check(ctx, "k", 1)
	if d.Allowed {
		t.Fatal("expected denial inside window")
	}
	mr.FastForward(11 * time.Second)
	d, _ = sw.Check(ctx, "k", 1)
	if !d.Allowed {
		t.Fatal("expected allow after old entries evicted")
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/limiter/algorithms/... -run SlidingWindow`

Expected: FAIL.

- [ ] **Step 3: Implement the Lua script**

Replace `internal/limiter/lua/sliding_window.lua` with:

```lua
-- KEYS[1] = sorted set key
-- ARGV[1] = max (integer)
-- ARGV[2] = window_seconds (integer)
-- ARGV[3] = now_ms (integer)
-- ARGV[4] = entry_id (unique string for ZADD)
-- ARGV[5] = mode: "check" or "quota"
-- Returns: { allowed (0/1), remaining (string-int), reset_at_ms (integer) }

local key      = KEYS[1]
local max      = tonumber(ARGV[1])
local window_s = tonumber(ARGV[2])
local now_ms   = tonumber(ARGV[3])
local entry_id = ARGV[4]
local mode     = ARGV[5]

local cutoff_ms = now_ms - window_s * 1000

-- Evict expired entries.
redis.call("ZREMRANGEBYSCORE", key, "-inf", cutoff_ms)

local count = redis.call("ZCARD", key)
local allowed = 0

if mode == "check" then
  if count < max then
    redis.call("ZADD", key, now_ms, entry_id)
    redis.call("EXPIRE", key, window_s + 60)
    count = count + 1
    allowed = 1
  end
elseif mode == "quota" then
  allowed = 1
end

local remaining = max - count
if remaining < 0 then remaining = 0 end

-- reset_at: when oldest entry in the window will fall out.
local oldest = redis.call("ZRANGE", key, 0, 0, "WITHSCORES")
local reset_at_ms = now_ms
if #oldest >= 2 then
  reset_at_ms = tonumber(oldest[2]) + window_s * 1000
end

return { allowed, tostring(remaining), reset_at_ms }
```

- [ ] **Step 4: Implement SlidingWindow**

Create `internal/limiter/algorithms/sliding_window.go`:

```go
package algorithms

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"github.com/habibalfauzan1/throttle/internal/limiter/lua"
)

type SlidingWindowParams struct {
	Max           int64
	WindowSeconds int64
	KeyPrefix     string
}

type SlidingWindow struct {
	rdb    redis.Scripter
	params SlidingWindowParams
	now    func() time.Time
	id     func() string
}

func NewSlidingWindow(rdb redis.Scripter, params SlidingWindowParams) *SlidingWindow {
	return &SlidingWindow{
		rdb:    rdb,
		params: params,
		now:    time.Now,
		id:     func() string { return uuid.NewString() },
	}
}

func (s *SlidingWindow) Name() string { return "sliding_window" }

func (s *SlidingWindow) bucketKey(k string) string {
	return s.params.KeyPrefix + ":" + k
}

func (s *SlidingWindow) eval(ctx context.Context, key, mode string) (Decision, error) {
	nowMs := s.now().UnixMilli()
	res, err := lua.SlidingWindow.Run(ctx, s.rdb,
		[]string{s.bucketKey(key)},
		s.params.Max, s.params.WindowSeconds, nowMs, s.id(), mode,
	).Slice()
	if err != nil {
		return Decision{}, fmt.Errorf("sliding_window eval: %w", err)
	}
	return parseSlidingWindowResult(res)
}

func parseSlidingWindowResult(res []interface{}) (Decision, error) {
	if len(res) != 3 {
		return Decision{}, fmt.Errorf("unexpected lua result length: %d", len(res))
	}
	allowedI, _ := res[0].(int64)
	remStr, _ := res[1].(string)
	rem, err := strconv.ParseFloat(remStr, 64)
	if err != nil {
		return Decision{}, err
	}
	resetMs, _ := res[2].(int64)
	return Decision{
		Allowed:   allowedI == 1,
		Remaining: rem,
		ResetAt:   time.UnixMilli(resetMs),
	}, nil
}

func (s *SlidingWindow) Check(ctx context.Context, key string, cost float64) (Decision, error) {
	return s.eval(ctx, key, "check")
}

func (s *SlidingWindow) Adjust(ctx context.Context, key string, delta float64) error {
	return nil
}

func (s *SlidingWindow) Quota(ctx context.Context, key string) (Decision, error) {
	return s.eval(ctx, key, "quota")
}
```

- [ ] **Step 5: Add uuid dependency**

Run: `go get github.com/google/uuid`

Expected: `go.mod` updated.

- [ ] **Step 6: Run tests to verify they pass**

Run: `go test ./internal/limiter/algorithms/... -v`

Expected: PASS all algorithm tests (token_bucket, fixed_window, sliding_window).

- [ ] **Step 7: Commit**

```bash
git add internal/limiter/lua/sliding_window.lua internal/limiter/algorithms/sliding_window.go internal/limiter/algorithms/sliding_window_test.go go.mod go.sum
git commit -m "feat(limiter): implement sliding window log algorithm"
```

---

## Task 9: Configuration types and YAML loader

**Files:**
- Create: `internal/limiter/config/config.go`
- Create: `internal/limiter/config/config_test.go`
- Create: `config/rules.yaml` (sample)

- [ ] **Step 1: Write the failing test**

Create `internal/limiter/config/config_test.go`:

```go
package config

import (
	"os"
	"path/filepath"
	"testing"
)

func writeTemp(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "rules.yaml")
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoad_TokenBucketRule(t *testing.T) {
	p := writeTemp(t, `
rules:
  llm_spend_daily:
    algorithm: token_bucket
    capacity: 1.0
    refill_per_second: 0.0000115740
    reservation_ttl_seconds: 300
    on_redis_error: fail_closed
`)
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	r, ok := c.Rules["llm_spend_daily"]
	if !ok {
		t.Fatal("rule not loaded")
	}
	if r.Algorithm != "token_bucket" {
		t.Fatalf("want token_bucket, got %s", r.Algorithm)
	}
	if r.Capacity != 1.0 {
		t.Fatalf("want capacity=1.0, got %v", r.Capacity)
	}
	if r.OnRedisError != "fail_closed" {
		t.Fatalf("want fail_closed, got %s", r.OnRedisError)
	}
	if r.ReservationTTLSeconds != 300 {
		t.Fatalf("want 300s reservation TTL, got %d", r.ReservationTTLSeconds)
	}
}

func TestLoad_FixedWindowRule(t *testing.T) {
	p := writeTemp(t, `
rules:
  signup_per_ip:
    algorithm: fixed_window
    window_seconds: 3600
    max: 5
    on_redis_error: fail_open
`)
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	r := c.Rules["signup_per_ip"]
	if r.Max != 5 || r.WindowSeconds != 3600 {
		t.Fatalf("want max=5 window=3600, got max=%d window=%d", r.Max, r.WindowSeconds)
	}
}

func TestLoad_RejectsUnknownAlgorithm(t *testing.T) {
	p := writeTemp(t, `
rules:
  bad:
    algorithm: leaky_bucket
`)
	_, err := Load(p)
	if err == nil {
		t.Fatal("expected error for unknown algorithm")
	}
}

func TestLoad_RejectsMissingFailMode(t *testing.T) {
	p := writeTemp(t, `
rules:
  no_fail_mode:
    algorithm: fixed_window
    window_seconds: 60
    max: 10
`)
	_, err := Load(p)
	if err == nil {
		t.Fatal("expected error for missing on_redis_error")
	}
}

func TestLoad_DefaultsReservationTTL(t *testing.T) {
	p := writeTemp(t, `
rules:
  rb:
    algorithm: token_bucket
    capacity: 1.0
    refill_per_second: 0.001
    on_redis_error: fail_closed
`)
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if c.Rules["rb"].ReservationTTLSeconds != 60 {
		t.Fatalf("want default 60s, got %d", c.Rules["rb"].ReservationTTLSeconds)
	}
}

func TestVersion_ChangesOnContent(t *testing.T) {
	p := writeTemp(t, `
rules:
  r1:
    algorithm: fixed_window
    window_seconds: 60
    max: 10
    on_redis_error: fail_open
`)
	c1, _ := Load(p)
	if err := os.WriteFile(p, []byte(`
rules:
  r1:
    algorithm: fixed_window
    window_seconds: 60
    max: 20
    on_redis_error: fail_open
`), 0o644); err != nil {
		t.Fatal(err)
	}
	c2, _ := Load(p)
	if c1.Version == c2.Version {
		t.Fatal("version should differ after content change")
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/limiter/config/...`

Expected: FAIL — undefined `Load`, `Config`, etc.

- [ ] **Step 3: Implement the loader**

Create `internal/limiter/config/config.go`:

```go
package config

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

// Rule is a single rule definition. Some fields are algorithm-specific;
// validation enforces that the right ones are present.
type Rule struct {
	Algorithm             string  `yaml:"algorithm"`
	Capacity              float64 `yaml:"capacity"`
	RefillPerSecond       float64 `yaml:"refill_per_second"`
	WindowSeconds         int64   `yaml:"window_seconds"`
	Max                   int64   `yaml:"max"`
	ReservationTTLSeconds int64   `yaml:"reservation_ttl_seconds"`
	OnRedisError          string  `yaml:"on_redis_error"` // "fail_open" | "fail_closed"
}

type Config struct {
	Rules   map[string]Rule `yaml:"rules"`
	Version string          `yaml:"-"` // sha256 of file content
}

const (
	AlgoTokenBucket   = "token_bucket"
	AlgoFixedWindow   = "fixed_window"
	AlgoSlidingWindow = "sliding_window"

	FailOpen   = "fail_open"
	FailClosed = "fail_closed"

	defaultReservationTTLSeconds = 60
)

func Load(path string) (*Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	var c Config
	if err := yaml.Unmarshal(raw, &c); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	for name, r := range c.Rules {
		if err := validate(name, &r); err != nil {
			return nil, err
		}
		c.Rules[name] = r
	}
	sum := sha256.Sum256(raw)
	c.Version = hex.EncodeToString(sum[:8])
	return &c, nil
}

func validate(name string, r *Rule) error {
	switch r.Algorithm {
	case AlgoTokenBucket:
		if r.Capacity <= 0 {
			return fmt.Errorf("rule %q: capacity must be > 0", name)
		}
		if r.RefillPerSecond < 0 {
			return fmt.Errorf("rule %q: refill_per_second must be >= 0", name)
		}
	case AlgoFixedWindow, AlgoSlidingWindow:
		if r.WindowSeconds <= 0 {
			return fmt.Errorf("rule %q: window_seconds must be > 0", name)
		}
		if r.Max <= 0 {
			return fmt.Errorf("rule %q: max must be > 0", name)
		}
	case "":
		return fmt.Errorf("rule %q: algorithm required", name)
	default:
		return fmt.Errorf("rule %q: unknown algorithm %q", name, r.Algorithm)
	}
	switch r.OnRedisError {
	case FailOpen, FailClosed:
	case "":
		return fmt.Errorf("rule %q: on_redis_error required (%s|%s)", name, FailOpen, FailClosed)
	default:
		return fmt.Errorf("rule %q: invalid on_redis_error %q", name, r.OnRedisError)
	}
	if r.ReservationTTLSeconds == 0 {
		r.ReservationTTLSeconds = defaultReservationTTLSeconds
	}
	return nil
}
```

- [ ] **Step 4: Add yaml dependency**

Run: `go get gopkg.in/yaml.v3`

Expected: `go.mod` updated.

- [ ] **Step 5: Run tests to verify they pass**

Run: `go test ./internal/limiter/config/... -v`

Expected: PASS for all 6 tests.

- [ ] **Step 6: Create sample rules.yaml**

Create `config/rules.yaml`:

```yaml
rules:
  llm_spend_daily:
    algorithm: token_bucket
    capacity: 0.10            # 10 cents/day demo cap
    refill_per_second: 0.00000115740  # 0.10 / 86400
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

- [ ] **Step 7: Commit**

```bash
git add internal/limiter/config/ config/rules.yaml go.mod go.sum
git commit -m "feat(limiter): YAML rule config loader with validation"
```

---

## Task 10: Hot-reload watcher

**Files:**
- Create: `internal/limiter/config/watcher.go`
- Create: `internal/limiter/config/watcher_test.go`

- [ ] **Step 1: Add fsnotify dependency**

Run: `go get github.com/fsnotify/fsnotify`

Expected: `go.mod` updated.

- [ ] **Step 2: Write the failing test**

Create `internal/limiter/config/watcher_test.go`:

```go
package config

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestWatcher_FiresOnChange(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "rules.yaml")
	initial := `
rules:
  r:
    algorithm: fixed_window
    window_seconds: 60
    max: 5
    on_redis_error: fail_open
`
	if err := os.WriteFile(p, []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}

	var updates atomic.Int32
	var lastVersion atomic.Value
	w, err := NewWatcher(p, func(c *Config) {
		updates.Add(1)
		lastVersion.Store(c.Version)
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go w.Run(ctx)
	defer w.Close()

	// First load fires immediately.
	waitFor(t, 2*time.Second, func() bool { return updates.Load() >= 1 })

	v1 := lastVersion.Load().(string)

	// Modify the file.
	updated := `
rules:
  r:
    algorithm: fixed_window
    window_seconds: 60
    max: 10
    on_redis_error: fail_open
`
	if err := os.WriteFile(p, []byte(updated), 0o644); err != nil {
		t.Fatal(err)
	}

	waitFor(t, 5*time.Second, func() bool {
		v := lastVersion.Load()
		return v != nil && v.(string) != v1
	})
}

func waitFor(t *testing.T, d time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("condition not met within deadline")
}
```

- [ ] **Step 3: Run test to verify it fails**

Run: `go test ./internal/limiter/config/... -run Watcher`

Expected: FAIL — undefined `NewWatcher`.

- [ ] **Step 4: Implement the watcher**

Create `internal/limiter/config/watcher.go`:

```go
package config

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

type OnChange func(*Config)

type Watcher struct {
	path     string
	onChange OnChange
	fsw      *fsnotify.Watcher
	mu       sync.Mutex
	current  *Config
}

func NewWatcher(path string, onChange OnChange) (*Watcher, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	fsw, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	if err := fsw.Add(filepath.Dir(abs)); err != nil {
		_ = fsw.Close()
		return nil, fmt.Errorf("watch dir: %w", err)
	}
	return &Watcher{path: abs, onChange: onChange, fsw: fsw}, nil
}

func (w *Watcher) Run(ctx context.Context) {
	w.tryLoad()

	debounce := time.NewTimer(time.Hour)
	debounce.Stop()
	pending := false

	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-w.fsw.Events:
			if !ok {
				return
			}
			if filepath.Clean(ev.Name) != w.path {
				continue
			}
			if ev.Op&(fsnotify.Write|fsnotify.Create|fsnotify.Rename) == 0 {
				continue
			}
			pending = true
			if !debounce.Stop() {
				select {
				case <-debounce.C:
				default:
				}
			}
			debounce.Reset(150 * time.Millisecond)
		case <-debounce.C:
			if pending {
				w.tryLoad()
				pending = false
			}
		case <-w.fsw.Errors:
			// Logged at server level; keep watching.
		}
	}
}

func (w *Watcher) tryLoad() {
	c, err := Load(w.path)
	if err != nil {
		return
	}
	w.mu.Lock()
	w.current = c
	w.mu.Unlock()
	w.onChange(c)
}

func (w *Watcher) Current() *Config {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.current
}

func (w *Watcher) Close() error { return w.fsw.Close() }
```

- [ ] **Step 5: Run tests to verify they pass**

Run: `go test ./internal/limiter/config/... -v`

Expected: PASS all config tests.

- [ ] **Step 6: Commit**

```bash
git add internal/limiter/config/watcher.go internal/limiter/config/watcher_test.go go.mod go.sum
git commit -m "feat(limiter): hot-reload YAML rules via fsnotify"
```

---

## Task 11: Reservation store

**Files:**
- Create: `internal/limiter/reservation/reservation.go`
- Create: `internal/limiter/reservation/reservation_test.go`

Stores `reservation:{uuid} → {key, rule, reserved_cost}` with per-rule TTL.

- [ ] **Step 1: Write the failing test**

Create `internal/limiter/reservation/reservation_test.go`:

```go
package reservation

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func newStore(t *testing.T) (*Store, *miniredis.Miniredis) {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	return New(rdb), mr
}

func TestReserve_RoundTrip(t *testing.T) {
	s, _ := newStore(t)
	ctx := context.Background()

	id, err := s.Reserve(ctx, Reservation{
		Key:      "u1",
		Rule:     "llm_spend_daily",
		Cost:     0.05,
		TTL:      60 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	if id == "" {
		t.Fatal("empty id")
	}

	got, err := s.Take(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Key != "u1" || got.Rule != "llm_spend_daily" || got.Cost != 0.05 {
		t.Fatalf("round-trip mismatch: %+v", got)
	}
}

func TestTake_TwiceReturnsNotFound(t *testing.T) {
	s, _ := newStore(t)
	ctx := context.Background()
	id, _ := s.Reserve(ctx, Reservation{Key: "k", Rule: "r", Cost: 1, TTL: time.Minute})
	_, err := s.Take(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Take(ctx, id)
	if err != ErrNotFound {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestTake_AfterTTLReturnsNotFound(t *testing.T) {
	s, mr := newStore(t)
	ctx := context.Background()
	id, _ := s.Reserve(ctx, Reservation{Key: "k", Rule: "r", Cost: 1, TTL: 5 * time.Second})
	mr.FastForward(6 * time.Second)
	_, err := s.Take(ctx, id)
	if err != ErrNotFound {
		t.Fatalf("want ErrNotFound after TTL, got %v", err)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/limiter/reservation/...`

Expected: FAIL.

- [ ] **Step 3: Implement the store**

Create `internal/limiter/reservation/reservation.go`:

```go
package reservation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

var ErrNotFound = errors.New("reservation not found or expired")

type Reservation struct {
	Key  string        `json:"key"`
	Rule string        `json:"rule"`
	Cost float64       `json:"cost"`
	TTL  time.Duration `json:"-"`
}

type Store struct {
	rdb redis.UniversalClient
}

func New(rdb redis.UniversalClient) *Store {
	return &Store{rdb: rdb}
}

func key(id string) string { return "reservation:" + id }

func (s *Store) Reserve(ctx context.Context, r Reservation) (string, error) {
	id := uuid.NewString()
	body, err := json.Marshal(r)
	if err != nil {
		return "", err
	}
	if r.TTL <= 0 {
		return "", fmt.Errorf("reservation TTL must be > 0")
	}
	if err := s.rdb.Set(ctx, key(id), body, r.TTL).Err(); err != nil {
		return "", fmt.Errorf("reserve: %w", err)
	}
	return id, nil
}

// Take fetches and atomically deletes the reservation. Returns ErrNotFound
// if it does not exist (already taken or TTL-expired).
func (s *Store) Take(ctx context.Context, id string) (Reservation, error) {
	res, err := s.rdb.GetDel(ctx, key(id)).Bytes()
	if errors.Is(err, redis.Nil) {
		return Reservation{}, ErrNotFound
	}
	if err != nil {
		return Reservation{}, fmt.Errorf("take: %w", err)
	}
	var r Reservation
	if err := json.Unmarshal(res, &r); err != nil {
		return Reservation{}, fmt.Errorf("decode: %w", err)
	}
	return r, nil
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/limiter/reservation/... -v`

Expected: PASS all 3 tests.

- [ ] **Step 5: Commit**

```bash
git add internal/limiter/reservation/
git commit -m "feat(limiter): reservation store with TTL and atomic take"
```

---

## Task 12: Algorithm registry

**Files:**
- Create: `internal/limiter/algorithms/registry.go`
- Create: `internal/limiter/algorithms/registry_test.go`

Maps a rule name → constructed Algorithm. Rebuilt on every config reload.

- [ ] **Step 1: Write the failing test**

Create `internal/limiter/algorithms/registry_test.go`:

```go
package algorithms

import (
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	"github.com/habibalfauzan1/throttle/internal/limiter/config"
)

func TestBuildRegistry_AllAlgorithms(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	c := &config.Config{
		Rules: map[string]config.Rule{
			"a_tb": {Algorithm: config.AlgoTokenBucket, Capacity: 10, RefillPerSecond: 1, OnRedisError: config.FailClosed, ReservationTTLSeconds: 60},
			"a_fw": {Algorithm: config.AlgoFixedWindow, WindowSeconds: 60, Max: 5, OnRedisError: config.FailOpen, ReservationTTLSeconds: 60},
			"a_sw": {Algorithm: config.AlgoSlidingWindow, WindowSeconds: 60, Max: 5, OnRedisError: config.FailOpen, ReservationTTLSeconds: 60},
		},
	}

	reg, err := BuildRegistry(rdb, c)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a_tb", "a_fw", "a_sw"} {
		a, ok := reg.Get(name)
		if !ok {
			t.Fatalf("missing %s", name)
		}
		if a == nil {
			t.Fatalf("nil algorithm for %s", name)
		}
	}
	if _, ok := reg.Get("nope"); ok {
		t.Fatal("unknown rule should not be in registry")
	}
}
```

- [ ] **Step 2: Implement the registry**

Create `internal/limiter/algorithms/registry.go`:

```go
package algorithms

import (
	"fmt"

	"github.com/redis/go-redis/v9"

	"github.com/habibalfauzan1/throttle/internal/limiter/config"
)

type Registry struct {
	algos map[string]Algorithm
}

func (r *Registry) Get(name string) (Algorithm, bool) {
	a, ok := r.algos[name]
	return a, ok
}

func BuildRegistry(rdb redis.Scripter, c *config.Config) (*Registry, error) {
	out := &Registry{algos: make(map[string]Algorithm, len(c.Rules))}
	for name, rule := range c.Rules {
		a, err := buildOne(rdb, name, rule)
		if err != nil {
			return nil, fmt.Errorf("rule %q: %w", name, err)
		}
		out.algos[name] = a
	}
	return out, nil
}

func buildOne(rdb redis.Scripter, name string, r config.Rule) (Algorithm, error) {
	prefix := r.Algorithm[:2] + ":" + name // "tb:llm_spend_daily"
	switch r.Algorithm {
	case config.AlgoTokenBucket:
		return NewTokenBucket(rdb, TokenBucketParams{
			Capacity:     r.Capacity,
			RefillPerSec: r.RefillPerSecond,
			KeyPrefix:    prefix,
		}), nil
	case config.AlgoFixedWindow:
		return NewFixedWindow(rdb, FixedWindowParams{
			Max:           r.Max,
			WindowSeconds: r.WindowSeconds,
			KeyPrefix:     prefix,
		}), nil
	case config.AlgoSlidingWindow:
		return NewSlidingWindow(rdb, SlidingWindowParams{
			Max:           r.Max,
			WindowSeconds: r.WindowSeconds,
			KeyPrefix:     prefix,
		}), nil
	default:
		return nil, ErrUnknownAlgorithm
	}
}
```

- [ ] **Step 3: Run tests to verify they pass**

Run: `go test ./internal/limiter/algorithms/... -run BuildRegistry -v`

Expected: PASS.

- [ ] **Step 4: Commit**

```bash
git add internal/limiter/algorithms/registry.go internal/limiter/algorithms/registry_test.go
git commit -m "feat(limiter): algorithm registry from config"
```

---

## Task 13: Observability — Prometheus metrics + zerolog

**Files:**
- Create: `internal/limiter/observability/metrics.go`
- Create: `internal/limiter/observability/logging.go`

- [ ] **Step 1: Add deps**

Run: `go get github.com/prometheus/client_golang github.com/rs/zerolog`

Expected: deps added.

- [ ] **Step 2: Implement metrics**

Create `internal/limiter/observability/metrics.go`:

```go
package observability

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var (
	CheckDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "limiter_check_duration_seconds",
		Help:    "Duration of /v1/check including Redis round-trip.",
		Buckets: []float64{0.0001, 0.0005, 0.001, 0.002, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 1},
	}, []string{"rule"})

	CheckTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "limiter_check_total",
		Help: "Number of /v1/check calls broken down by rule and decision.",
	}, []string{"rule", "decision"})

	RedisErrors = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "limiter_redis_errors_total",
		Help: "Redis errors encountered during checks.",
	}, []string{"rule", "op"})

	ReservationsActive = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "limiter_reservations_active_estimate",
		Help: "Approximate count of active reservations (sampled).",
	})

	ReloadTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "limiter_config_reload_total",
		Help: "Config reload attempts.",
	}, []string{"result"})
)
```

- [ ] **Step 3: Implement logging**

Create `internal/limiter/observability/logging.go`:

```go
package observability

import (
	"os"
	"time"

	"github.com/rs/zerolog"
)

func NewLogger(env string) zerolog.Logger {
	zerolog.TimeFieldFormat = time.RFC3339Nano
	lvl := zerolog.InfoLevel
	if env == "dev" {
		lvl = zerolog.DebugLevel
	}
	return zerolog.New(os.Stdout).Level(lvl).With().Timestamp().Logger()
}
```

- [ ] **Step 4: Build to verify**

Run: `go build ./...`

Expected: no errors.

- [ ] **Step 5: Commit**

```bash
git add internal/limiter/observability/ go.mod go.sum
git commit -m "feat(limiter): Prometheus metrics and structured logging"
```

---

## Task 14: HTTP server — request/response types and middleware

**Files:**
- Create: `internal/limiter/server/server.go` (types only in this task)
- Create: `internal/limiter/server/middleware.go`

- [ ] **Step 1: Define request/response types**

Create `internal/limiter/server/server.go`:

```go
package server

import (
	"net/http"
	"sync/atomic"

	"github.com/redis/go-redis/v9"
	"github.com/rs/zerolog"

	"github.com/habibalfauzan1/throttle/internal/limiter/algorithms"
	"github.com/habibalfauzan1/throttle/internal/limiter/config"
	"github.com/habibalfauzan1/throttle/internal/limiter/reservation"
)

type CheckRequest struct {
	Key  string  `json:"key"`
	Rule string  `json:"rule"`
	Cost float64 `json:"cost"`
}

type CheckResponse struct {
	Allowed       bool    `json:"allowed"`
	Remaining     float64 `json:"remaining"`
	ResetAtMs     int64   `json:"reset_at_ms"`
	ReservationID string  `json:"reservation_id,omitempty"`
	RetryAfterMs  int64   `json:"retry_after_ms,omitempty"`
}

type ReconcileRequest struct {
	ReservationID string  `json:"reservation_id"`
	ActualCost    float64 `json:"actual_cost"`
}

type ReconcileResponse struct {
	OK bool `json:"ok"`
}

type QuotaRule struct {
	Name      string  `json:"name"`
	Remaining float64 `json:"remaining"`
	ResetAtMs int64   `json:"reset_at_ms"`
}

type QuotaResponse struct {
	Rules []QuotaRule `json:"rules"`
}

type ErrorResponse struct {
	Error string `json:"error"`
}

// Server holds all dependencies and atomically swappable state.
type Server struct {
	rdb         redis.UniversalClient
	logger      zerolog.Logger
	rules       atomic.Pointer[config.Config]
	registry    atomic.Pointer[algorithms.Registry]
	reservations *reservation.Store
}

func New(rdb redis.UniversalClient, logger zerolog.Logger, resv *reservation.Store) *Server {
	return &Server{rdb: rdb, logger: logger, reservations: resv}
}

// SwapConfig atomically replaces rules + registry. Called on every reload.
func (s *Server) SwapConfig(c *config.Config, reg *algorithms.Registry) {
	s.rules.Store(c)
	s.registry.Store(reg)
}

func (s *Server) currentConfig() *config.Config { return s.rules.Load() }
func (s *Server) currentRegistry() *algorithms.Registry { return s.registry.Load() }

// Routes returns a fresh ServeMux. Caller wraps with middleware.
func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/check", s.handleCheck)
	mux.HandleFunc("POST /v1/reconcile", s.handleReconcile)
	mux.HandleFunc("GET /v1/quota/{key}", s.handleQuota)
	mux.HandleFunc("GET /healthz", s.handleHealth)
	return mux
}

// Stub handlers — implemented in Task 15.
func (s *Server) handleCheck(w http.ResponseWriter, r *http.Request)     { http.Error(w, "not implemented", http.StatusNotImplemented) }
func (s *Server) handleReconcile(w http.ResponseWriter, r *http.Request) { http.Error(w, "not implemented", http.StatusNotImplemented) }
func (s *Server) handleQuota(w http.ResponseWriter, r *http.Request)     { http.Error(w, "not implemented", http.StatusNotImplemented) }
func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request)    { http.Error(w, "not implemented", http.StatusNotImplemented) }
```

- [ ] **Step 2: Implement middleware**

Create `internal/limiter/server/middleware.go`:

```go
package server

import (
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"
)

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(c int) {
	r.status = c
	r.ResponseWriter.WriteHeader(c)
}

// LoggingMiddleware attaches a per-request logger and times the request.
func LoggingMiddleware(base zerolog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			rid := uuid.NewString()
			rec := &statusRecorder{ResponseWriter: w, status: 200}
			lg := base.With().Str("request_id", rid).Str("method", r.Method).Str("path", r.URL.Path).Logger()
			ctx := lg.WithContext(r.Context())
			next.ServeHTTP(rec, r.WithContext(ctx))
			lg.Info().
				Int("status", rec.status).
				Dur("duration", time.Since(start)).
				Msg("request")
		})
	}
}

// RecoveryMiddleware turns panics into 500s without crashing the server.
func RecoveryMiddleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if rec := recover(); rec != nil {
					zerolog.Ctx(r.Context()).Error().Interface("panic", rec).Msg("panic recovered")
					http.Error(w, `{"error":"internal"}`, http.StatusInternalServerError)
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}
```

- [ ] **Step 3: Build to verify**

Run: `go build ./...`

Expected: no errors. (Requires Go 1.22+ for the `POST /v1/check` mux pattern syntax.)

- [ ] **Step 4: Commit**

```bash
git add internal/limiter/server/
git commit -m "feat(limiter): HTTP server scaffolding and middleware"
```

---

## Task 15: HTTP handlers

**Files:**
- Modify: `internal/limiter/server/server.go`
- Create: `internal/limiter/server/server_test.go`

- [ ] **Step 1: Write the failing test**

Create `internal/limiter/server/server_test.go`:

```go
package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/rs/zerolog"

	"github.com/habibalfauzan1/throttle/internal/limiter/algorithms"
	"github.com/habibalfauzan1/throttle/internal/limiter/config"
	"github.com/habibalfauzan1/throttle/internal/limiter/reservation"
)

func newTestServer(t *testing.T) (*Server, *miniredis.Miniredis, *config.Config) {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	cfg := &config.Config{
		Version: "test",
		Rules: map[string]config.Rule{
			"spend": {Algorithm: config.AlgoTokenBucket, Capacity: 1.0, RefillPerSecond: 0, ReservationTTLSeconds: 60, OnRedisError: config.FailClosed},
			"signup": {Algorithm: config.AlgoFixedWindow, WindowSeconds: 60, Max: 2, ReservationTTLSeconds: 60, OnRedisError: config.FailOpen},
		},
	}
	reg, err := algorithms.BuildRegistry(rdb, cfg)
	if err != nil {
		t.Fatal(err)
	}
	resv := reservation.New(rdb)
	srv := New(rdb, zerolog.Nop(), resv)
	srv.SwapConfig(cfg, reg)
	return srv, mr, cfg
}

func doJSON(t *testing.T, srv *Server, method, path string, body any) (*http.Response, []byte) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf).WithContext(context.Background())
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, req)
	out := rec.Body.Bytes()
	return rec.Result(), out
}

func TestCheck_AllowedReturnsReservation(t *testing.T) {
	srv, _, _ := newTestServer(t)
	resp, body := doJSON(t, srv, "POST", "/v1/check", CheckRequest{Key: "u", Rule: "spend", Cost: 0.1})
	if resp.StatusCode != 200 {
		t.Fatalf("status=%d body=%s", resp.StatusCode, body)
	}
	var r CheckResponse
	_ = json.Unmarshal(body, &r)
	if !r.Allowed || r.ReservationID == "" {
		t.Fatalf("want allowed+reservation, got %+v", r)
	}
}

func TestCheck_DeniedHasNoReservation(t *testing.T) {
	srv, _, _ := newTestServer(t)
	_, _ = doJSON(t, srv, "POST", "/v1/check", CheckRequest{Key: "u", Rule: "spend", Cost: 1.0})
	_, body := doJSON(t, srv, "POST", "/v1/check", CheckRequest{Key: "u", Rule: "spend", Cost: 0.5})
	var r CheckResponse
	_ = json.Unmarshal(body, &r)
	if r.Allowed {
		t.Fatal("expected denial")
	}
	if r.ReservationID != "" {
		t.Fatal("denied response must not contain reservation_id")
	}
	if r.RetryAfterMs <= 0 {
		t.Fatal("denied response should include retry_after_ms")
	}
}

func TestCheck_UnknownRuleReturns400(t *testing.T) {
	srv, _, _ := newTestServer(t)
	resp, _ := doJSON(t, srv, "POST", "/v1/check", CheckRequest{Key: "u", Rule: "nope", Cost: 0.1})
	if resp.StatusCode != 400 {
		t.Fatalf("want 400, got %d", resp.StatusCode)
	}
}

func TestReconcile_RefundsBucket(t *testing.T) {
	srv, _, _ := newTestServer(t)
	_, body := doJSON(t, srv, "POST", "/v1/check", CheckRequest{Key: "u", Rule: "spend", Cost: 0.5})
	var c CheckResponse
	_ = json.Unmarshal(body, &c)

	resp, _ := doJSON(t, srv, "POST", "/v1/reconcile", ReconcileRequest{ReservationID: c.ReservationID, ActualCost: 0.2})
	if resp.StatusCode != 200 {
		t.Fatalf("status=%d", resp.StatusCode)
	}

	resp2, body2 := doJSON(t, srv, "GET", "/v1/quota/u", nil)
	if resp2.StatusCode != 200 {
		t.Fatalf("status=%d body=%s", resp2.StatusCode, body2)
	}
	var q QuotaResponse
	_ = json.Unmarshal(body2, &q)
	for _, ru := range q.Rules {
		if ru.Name == "spend" {
			if !approxEqServer(ru.Remaining, 0.8) {
				t.Fatalf("want spend remaining≈0.8 after refund, got %v", ru.Remaining)
			}
		}
	}
}

func TestReconcile_UnknownReservationReturnsOK(t *testing.T) {
	srv, _, _ := newTestServer(t)
	resp, _ := doJSON(t, srv, "POST", "/v1/reconcile", ReconcileRequest{ReservationID: "00000000-0000-0000-0000-000000000000", ActualCost: 0.1})
	if resp.StatusCode != 200 {
		t.Fatalf("idempotent reconcile must be 200, got %d", resp.StatusCode)
	}
}

func TestHealth_ReportsRuleVersion(t *testing.T) {
	srv, _, _ := newTestServer(t)
	resp, body := doJSON(t, srv, "GET", "/healthz", nil)
	if resp.StatusCode != 200 {
		t.Fatalf("status=%d", resp.StatusCode)
	}
	var h struct {
		OK          bool   `json:"ok"`
		RuleVersion string `json:"rule_version"`
	}
	_ = json.Unmarshal(body, &h)
	if !h.OK || h.RuleVersion != "test" {
		t.Fatalf("unexpected body: %s", body)
	}
}

func approxEqServer(a, b float64) bool {
	d := a - b
	if d < 0 {
		d = -d
	}
	return d < 1e-9
}

var _ = time.Second // unused-import shield in case of trimming
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/limiter/server/...`

Expected: FAIL — handlers return 501.

- [ ] **Step 3: Replace stub handlers in server.go**

Replace the four stub handlers at the bottom of `internal/limiter/server/server.go` with:

```go
func (s *Server) handleCheck(w http.ResponseWriter, r *http.Request) {
	var req CheckRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Key == "" || req.Rule == "" || req.Cost < 0 {
		writeError(w, http.StatusBadRequest, "key, rule required; cost must be >= 0")
		return
	}
	cfg := s.currentConfig()
	rule, ok := cfg.Rules[req.Rule]
	if !ok {
		writeError(w, http.StatusBadRequest, "unknown rule: "+req.Rule)
		return
	}
	algo, ok := s.currentRegistry().Get(req.Rule)
	if !ok {
		writeError(w, http.StatusInternalServerError, "registry missing rule: "+req.Rule)
		return
	}

	timer := observability.CheckDuration.WithLabelValues(req.Rule)
	start := time.Now()
	d, err := algo.Check(r.Context(), req.Key, req.Cost)
	timer.Observe(time.Since(start).Seconds())

	if err != nil {
		observability.RedisErrors.WithLabelValues(req.Rule, "check").Inc()
		if rule.OnRedisError == config.FailOpen {
			observability.CheckTotal.WithLabelValues(req.Rule, "fail_open_allow").Inc()
			writeJSON(w, http.StatusOK, CheckResponse{Allowed: true, Remaining: -1, ResetAtMs: 0})
			return
		}
		observability.CheckTotal.WithLabelValues(req.Rule, "fail_closed_deny").Inc()
		writeJSON(w, http.StatusOK, CheckResponse{Allowed: false, RetryAfterMs: 1000})
		return
	}

	resp := CheckResponse{
		Allowed:   d.Allowed,
		Remaining: d.Remaining,
		ResetAtMs: d.ResetAt.UnixMilli(),
	}
	if d.Allowed {
		// Only token_bucket rules return reservation IDs (others have no reconciliation).
		if rule.Algorithm == config.AlgoTokenBucket {
			id, rErr := s.reservations.Reserve(r.Context(), reservation.Reservation{
				Key:  req.Key,
				Rule: req.Rule,
				Cost: req.Cost,
				TTL:  time.Duration(rule.ReservationTTLSeconds) * time.Second,
			})
			if rErr != nil {
				observability.RedisErrors.WithLabelValues(req.Rule, "reserve").Inc()
				// Refund the bucket — we couldn't durably reserve.
				_ = algo.Adjust(r.Context(), req.Key, -req.Cost)
				writeError(w, http.StatusInternalServerError, "reserve: "+rErr.Error())
				return
			}
			resp.ReservationID = id
		}
		observability.CheckTotal.WithLabelValues(req.Rule, "allow").Inc()
	} else {
		retry := time.Until(d.ResetAt)
		if retry < time.Second {
			retry = time.Second
		}
		resp.RetryAfterMs = retry.Milliseconds()
		observability.CheckTotal.WithLabelValues(req.Rule, "deny").Inc()
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleReconcile(w http.ResponseWriter, r *http.Request) {
	var req ReconcileRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.ReservationID == "" {
		writeError(w, http.StatusBadRequest, "reservation_id required")
		return
	}
	resv, err := s.reservations.Take(r.Context(), req.ReservationID)
	if err == reservation.ErrNotFound {
		// Idempotent: reservation expired or already reconciled. Log and 200.
		zerolog.Ctx(r.Context()).Warn().Str("reservation_id", req.ReservationID).Msg("reconcile: reservation not found")
		writeJSON(w, http.StatusOK, ReconcileResponse{OK: true})
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	algo, ok := s.currentRegistry().Get(resv.Rule)
	if !ok {
		// Rule was removed between reserve and reconcile. Drop on the floor.
		writeJSON(w, http.StatusOK, ReconcileResponse{OK: true})
		return
	}
	delta := req.ActualCost - resv.Cost
	if err := algo.Adjust(r.Context(), resv.Key, delta); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, ReconcileResponse{OK: true})
}

func (s *Server) handleQuota(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if key == "" {
		writeError(w, http.StatusBadRequest, "key required")
		return
	}
	cfg := s.currentConfig()
	out := QuotaResponse{Rules: make([]QuotaRule, 0, len(cfg.Rules))}
	reg := s.currentRegistry()
	for name := range cfg.Rules {
		algo, ok := reg.Get(name)
		if !ok {
			continue
		}
		d, err := algo.Quota(r.Context(), key)
		if err != nil {
			observability.RedisErrors.WithLabelValues(name, "quota").Inc()
			continue
		}
		out.Rules = append(out.Rules, QuotaRule{
			Name:      name,
			Remaining: d.Remaining,
			ResetAtMs: d.ResetAt.UnixMilli(),
		})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	cfg := s.currentConfig()
	if cfg == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"ok": false, "reason": "no config loaded"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "rule_version": cfg.Version})
}
```

Add the helper functions at the bottom of the same file:

```go
func decodeJSON(r *http.Request, dst any) error {
	defer func() { _ = r.Body.Close() }()
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, ErrorResponse{Error: msg})
}
```

Add the imports at the top of `server.go` (replace the existing import block):

```go
import (
	"encoding/json"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/rs/zerolog"

	"github.com/habibalfauzan1/throttle/internal/limiter/algorithms"
	"github.com/habibalfauzan1/throttle/internal/limiter/config"
	"github.com/habibalfauzan1/throttle/internal/limiter/observability"
	"github.com/habibalfauzan1/throttle/internal/limiter/reservation"
)
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/limiter/server/... -v`

Expected: PASS for all 6 server tests.

- [ ] **Step 5: Commit**

```bash
git add internal/limiter/server/server.go internal/limiter/server/server_test.go
git commit -m "feat(limiter): implement /v1/check, /v1/reconcile, /v1/quota, /healthz"
```

---

## Task 16: Wire it together — `cmd/limiter/main.go`

**Files:**
- Create: `cmd/limiter/main.go`

- [ ] **Step 1: Write main**

Create `cmd/limiter/main.go`:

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

	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/rs/zerolog"

	"github.com/habibalfauzan1/throttle/internal/limiter/algorithms"
	"github.com/habibalfauzan1/throttle/internal/limiter/config"
	"github.com/habibalfauzan1/throttle/internal/limiter/observability"
	limiterredis "github.com/habibalfauzan1/throttle/internal/limiter/redis"
	"github.com/habibalfauzan1/throttle/internal/limiter/reservation"
	"github.com/habibalfauzan1/throttle/internal/limiter/server"
)

func main() {
	var (
		addr      = flag.String("addr", ":8081", "HTTP listen address")
		metrics   = flag.String("metrics-addr", ":8082", "Prometheus listen address")
		rulesPath = flag.String("rules", "config/rules.yaml", "path to rules YAML")
		redisAddr = flag.String("redis", "127.0.0.1:6379", "Redis address")
		env       = flag.String("env", "prod", "env: dev|prod")
	)
	flag.Parse()

	logger := observability.NewLogger(*env)

	rdb, err := limiterredis.New(limiterredis.Config{Addr: *redisAddr})
	if err != nil {
		logger.Fatal().Err(err).Msg("redis connect")
	}

	resv := reservation.New(rdb)
	srv := server.New(rdb, logger, resv)

	apply := func(c *config.Config) {
		reg, err := algorithms.BuildRegistry(rdb, c)
		if err != nil {
			observability.ReloadTotal.WithLabelValues("error").Inc()
			logger.Error().Err(err).Msg("rebuild registry")
			return
		}
		srv.SwapConfig(c, reg)
		observability.ReloadTotal.WithLabelValues("ok").Inc()
		logger.Info().Str("rule_version", c.Version).Int("rules", len(c.Rules)).Msg("config loaded")
	}

	// Synchronous initial load — fail fast if config is bad.
	initial, err := config.Load(*rulesPath)
	if err != nil {
		logger.Fatal().Err(err).Msg("initial config load")
	}
	apply(initial)
	if srv.SwapConfigGuard() == nil {
		logger.Fatal().Msg("initial config did not apply — aborting")
	}

	watcher, err := config.NewWatcher(*rulesPath, apply)
	if err != nil {
		logger.Fatal().Err(err).Msg("config watcher")
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	go watcher.Run(ctx)
	defer watcher.Close()

	httpSrv := &http.Server{
		Addr: *addr,
		Handler: server.LoggingMiddleware(logger)(
			server.RecoveryMiddleware()(srv.Routes()),
		),
		ReadHeaderTimeout: 5 * time.Second,
	}
	metricsSrv := &http.Server{
		Addr:              *metrics,
		Handler:           promhttp.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		logger.Info().Str("addr", *addr).Msg("limiter listening")
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Fatal().Err(err).Msg("http server")
		}
	}()
	go func() {
		logger.Info().Str("addr", *metrics).Msg("metrics listening")
		if err := metricsSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error().Err(err).Msg("metrics server")
		}
	}()

	<-ctx.Done()
	logger.Info().Msg("shutdown")
	shutdownCtx, c2 := context.WithTimeout(context.Background(), 5*time.Second)
	defer c2()
	_ = httpSrv.Shutdown(shutdownCtx)
	_ = metricsSrv.Shutdown(shutdownCtx)
}
```

- [ ] **Step 2: Add SwapConfigGuard helper to server**

Append to `internal/limiter/server/server.go`:

```go
// SwapConfigGuard returns the loaded config, or nil if none has been loaded.
// Used at startup to abort if the initial config load failed.
func (s *Server) SwapConfigGuard() *config.Config {
	return s.rules.Load()
}
```

- [ ] **Step 3: Build to verify**

Run: `go build ./...`

Expected: builds clean.

- [ ] **Step 4: Smoke test against real Redis**

In one terminal:

```bash
docker run --rm -p 6379:6379 redis:7-alpine
```

In another:

```bash
go build -o bin/limiter ./cmd/limiter
./bin/limiter -rules=config/rules.yaml -env=dev
```

In a third:

```bash
curl -s http://localhost:8081/healthz | jq .
curl -s -X POST http://localhost:8081/v1/check \
  -H 'content-type: application/json' \
  -d '{"key":"demo-user","rule":"llm_spend_per_minute","cost":0.01}' | jq .
curl -s http://localhost:8081/v1/quota/demo-user | jq .
```

Expected: `/healthz` returns `{"ok":true,"rule_version":"<hex>"}`. `/v1/check` returns `{"allowed":true,...,"reservation_id":"..."}`. `/v1/quota/...` lists all four rules.

- [ ] **Step 5: Smoke test hot-reload**

While the server is still running, edit `config/rules.yaml`: change `signup_per_ip.max` from 5 to 7. Save.

Within ~200ms, the server logs `config loaded` with a new `rule_version`. `curl http://localhost:8081/healthz` shows the new version.

- [ ] **Step 6: Commit**

```bash
git add cmd/limiter/main.go internal/limiter/server/server.go
git commit -m "feat(limiter): main binary wiring and graceful shutdown"
```

---

## Task 17: Integration test — full HTTP round-trip against real Redis via testcontainers

**Files:**
- Create: `internal/limiter/server/integration_test.go`

- [ ] **Step 1: Add testcontainers dependency**

Run: `go get github.com/testcontainers/testcontainers-go github.com/testcontainers/testcontainers-go/modules/redis`

Expected: deps added.

- [ ] **Step 2: Write the integration test**

Create `internal/limiter/server/integration_test.go`:

```go
//go:build integration

package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	tcredis "github.com/testcontainers/testcontainers-go/modules/redis"

	"github.com/redis/go-redis/v9"
	"github.com/rs/zerolog"

	"github.com/habibalfauzan1/throttle/internal/limiter/algorithms"
	"github.com/habibalfauzan1/throttle/internal/limiter/config"
	"github.com/habibalfauzan1/throttle/internal/limiter/reservation"
)

func TestIntegration_CheckThenReconcileAgainstRealRedis(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	c, err := tcredis.Run(ctx, "redis:7-alpine")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Terminate(ctx) })

	endpoint, err := c.ConnectionString(ctx)
	if err != nil {
		t.Fatal(err)
	}
	opts, err := redis.ParseURL(endpoint)
	if err != nil {
		t.Fatal(err)
	}
	rdb := redis.NewClient(opts)
	t.Cleanup(func() { _ = rdb.Close() })

	cfg := &config.Config{
		Version: "intg",
		Rules: map[string]config.Rule{
			"spend": {Algorithm: config.AlgoTokenBucket, Capacity: 1.0, RefillPerSecond: 0, ReservationTTLSeconds: 60, OnRedisError: config.FailClosed},
		},
	}
	reg, err := algorithms.BuildRegistry(rdb, cfg)
	if err != nil {
		t.Fatal(err)
	}
	srv := New(rdb, zerolog.Nop(), reservation.New(rdb))
	srv.SwapConfig(cfg, reg)

	body, _ := json.Marshal(CheckRequest{Key: "u", Rule: "spend", Cost: 0.5})
	req := httptest.NewRequest("POST", "/v1/check", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var checkResp CheckResponse
	_ = json.NewDecoder(rec.Body).Decode(&checkResp)
	if !checkResp.Allowed || checkResp.ReservationID == "" {
		t.Fatalf("unexpected: %+v", checkResp)
	}

	body, _ = json.Marshal(ReconcileRequest{ReservationID: checkResp.ReservationID, ActualCost: 0.3})
	req = httptest.NewRequest("POST", "/v1/reconcile", bytes.NewReader(body))
	rec = httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("reconcile status=%d", rec.Code)
	}

	req = httptest.NewRequest("GET", "/v1/quota/u", nil)
	rec = httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, req)
	var q QuotaResponse
	_ = json.NewDecoder(rec.Body).Decode(&q)
	// reserved 0.5 (bucket = 0.5) → reconcile actual 0.3 → delta = -0.2 (refund) → bucket = 0.7
	for _, r := range q.Rules {
		if r.Name == "spend" {
			if abs(r.Remaining-0.7) > 1e-9 {
				t.Fatalf("want remaining=0.7 after refund, got %v", r.Remaining)
			}
		}
	}
}

func abs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}
```

- [ ] **Step 3: Run integration tests**

Requires Docker running.

Run: `go test -tags=integration ./internal/limiter/server/... -v`

Expected: PASS. Test takes ~10–20s (container startup).

- [ ] **Step 4: Commit**

```bash
git add internal/limiter/server/integration_test.go go.mod go.sum
git commit -m "test(limiter): integration test against real Redis via testcontainers"
```

---

## Task 18: Dockerfile and dev compose

**Files:**
- Create: `deploy/Dockerfile.limiter`
- Create: `deploy/docker-compose.dev.yml`

- [ ] **Step 1: Create Dockerfile**

Create `deploy/Dockerfile.limiter`:

```dockerfile
# syntax=docker/dockerfile:1.7
FROM golang:1.22-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/limiter ./cmd/limiter

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/limiter /usr/local/bin/limiter
COPY --from=build /src/config /config
USER nonroot:nonroot
EXPOSE 8081 8082
ENTRYPOINT ["/usr/local/bin/limiter"]
CMD ["-rules=/config/rules.yaml","-redis=redis:6379","-addr=:8081","-metrics-addr=:8082"]
```

- [ ] **Step 2: Create dev compose**

Create `deploy/docker-compose.dev.yml`:

```yaml
services:
  redis:
    image: redis:7-alpine
    ports:
      - "6379:6379"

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
```

- [ ] **Step 3: Smoke test the container build**

Run: `docker compose -f deploy/docker-compose.dev.yml up --build`

In another terminal:

```bash
curl -s http://localhost:8081/healthz | jq .
curl -s http://localhost:8082/metrics | head -20
```

Expected: `/healthz` returns `{"ok":true,...}`; `/metrics` shows Prometheus output starting with `# HELP go_...`.

- [ ] **Step 4: Commit**

```bash
git add deploy/Dockerfile.limiter deploy/docker-compose.dev.yml
git commit -m "build(limiter): Dockerfile and dev docker-compose"
```

---

## Task 19: CI

**Files:**
- Create: `.github/workflows/ci.yml`

- [ ] **Step 1: Create the workflow**

Create `.github/workflows/ci.yml`:

```yaml
name: ci

on:
  push:
    branches: [main]
  pull_request:

jobs:
  test:
    runs-on: ubuntu-latest
    services:
      redis:
        image: redis:7-alpine
        ports: ['6379:6379']
        options: --health-cmd "redis-cli ping" --health-interval 5s --health-timeout 3s --health-retries 5
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with:
          go-version: '1.22'
          cache: true
      - name: vet
        run: go vet ./...
      - name: build
        run: go build ./...
      - name: unit tests
        run: go test -race ./...
      - name: integration tests
        run: go test -tags=integration ./...
        env:
          REDIS_ADDR: 127.0.0.1:6379

  lint:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with:
          go-version: '1.22'
      - uses: golangci/golangci-lint-action@v6
        with:
          version: v1.59
```

- [ ] **Step 2: Commit**

```bash
git add .github/workflows/ci.yml
git commit -m "ci: lint, test (race), and integration test on every push"
```

---

## Task 20: k6 load tests

**Files:**
- Create: `loadtest/k6_limiter.js`
- Create: `loadtest/README.md`

- [ ] **Step 1: Write the k6 script**

Create `loadtest/k6_limiter.js`:

```javascript
import http from 'k6/http';
import { check } from 'k6';
import { Trend } from 'k6/metrics';

export const options = {
  scenarios: {
    sustained: {
      executor: 'constant-arrival-rate',
      rate: 10000,           // 10k req/s
      timeUnit: '1s',
      duration: '60s',
      preAllocatedVUs: 200,
      maxVUs: 500,
    },
  },
  thresholds: {
    http_req_duration: ['p(99)<5', 'p(50)<2'], // ms
    http_req_failed: ['rate<0.001'],
  },
};

const checkLatency = new Trend('check_latency_ms', true);

export default function () {
  const url = `${__ENV.LIMITER_URL || 'http://localhost:8081'}/v1/check`;
  const userId = `u${(__VU * 100000) + __ITER}`; // unique-ish to avoid all hitting one bucket
  const payload = JSON.stringify({
    key: userId,
    rule: 'llm_spend_per_minute',
    cost: 0.0001,
  });
  const params = { headers: { 'Content-Type': 'application/json' } };
  const res = http.post(url, payload, params);
  checkLatency.add(res.timings.duration);
  check(res, {
    'status 200': (r) => r.status === 200,
    'has body': (r) => r.body && r.body.length > 0,
  });
}
```

- [ ] **Step 2: Create the loadtest README**

Create `loadtest/README.md`:

```markdown
# Throttle Load Tests

These tests must be run from a **separate machine** from the one running the limiter,
otherwise the load generator competes for CPU with the service and the numbers
measure the wrong thing.

## How to run

1. On the limiter machine, run the limiter pointed at a real Redis (not miniredis).
2. From a second machine with k6 installed:

```
LIMITER_URL=https://limiter.example.com k6 run k6_limiter.js
```

3. k6 prints p50, p95, p99, and req/s. Save the JSON output:

```
k6 run --summary-export=results/$(date +%Y%m%d)-$(git rev-parse --short HEAD).json k6_limiter.js
```

## What the README publishes

- `p50` and `p99` of `http_req_duration` (the gateway-observed call latency).
- Sustained req/s (target: 10k).
- Allow/deny ratio (informational; varies with the test config).

The numbers in the project README must match the JSON file in `results/`
that has the most recent SHA. Do not edit the README numbers without re-running
and committing the matching results file.
```

- [ ] **Step 3: Commit**

```bash
git add loadtest/
git commit -m "test(limiter): k6 load test scripts and runbook"
```

---

## Task 21: Documentation pass

**Files:**
- Create: `docs/architecture.md`
- Create: `docs/algorithms.md`
- Create: `docs/failure-modes.md`
- Modify: `README.md`

- [ ] **Step 1: Write architecture overview**

Create `docs/architecture.md`:

```markdown
# Throttle — Architecture

> Limiter-only view. Gateway and dashboard are separate plans.

## Components in this plan

- `cmd/limiter` — single Go binary, exposes `:8081` (HTTP API) and `:8082` (Prometheus).
- Redis — source of truth for all quota state; reservations also live here.
- YAML rule config — hot-reloaded from disk via `fsnotify`.

## Request flow

1. Caller sends `POST /v1/check {key, rule, cost}`.
2. Limiter looks up the rule. If unknown → 400.
3. Limiter runs the algorithm's Lua script atomically against Redis.
4. On allow + token bucket: limiter creates a reservation in Redis (UUID → reserved cost) with per-rule TTL and returns it.
5. On deny: limiter returns `retry_after_ms` derived from the bucket's `reset_at`.
6. Caller (later) sends `POST /v1/reconcile {reservation_id, actual_cost}`.
7. Limiter takes the reservation atomically (`GETDEL`), computes `delta = actual − reserved`, and runs the algorithm's `Adjust` (Lua atomic) against the bucket. May leave the bucket negative.

## Concurrency story

All state mutations go through Lua scripts run via `EVAL`. Read-modify-write happens inside Redis as a single operation, so checks never race against each other. The race-condition test in `internal/limiter/algorithms/token_bucket_race_test.go` proves this end-to-end: 200 goroutines × 20 calls → exactly `capacity / cost` allowed, never more.

## Hot-reload

Rules are watched via `fsnotify`. On change (debounced 150ms), the file is reloaded; on parse success, a new algorithm registry is built and atomically swapped on the running server with `atomic.Pointer`. In-flight requests use whichever pointer they captured at request entry. No locks on the hot path.

## Failure modes

Each rule declares `on_redis_error: fail_open | fail_closed`. On Redis failure during a check, the rule's policy decides. See [failure-modes.md](failure-modes.md).
```

- [ ] **Step 2: Write algorithms doc**

Create `docs/algorithms.md`:

```markdown
# Throttle — Algorithms

| Algorithm | Used for | Why this one |
|---|---|---|
| Token bucket | Per-key dollar quotas | Bursts up to capacity; smooth refill; supports float costs naturally. Reservation+reconcile pattern hangs off it. |
| Fixed window | Signup/key issuance abuse limits | Simplest; cheap; "5 in 60s" maps directly. Suffers from boundary-burst issues that don't matter for low-frequency abuse. |
| Sliding window log | Anomaly detection on the dashboard | Accurate at small windows. Higher memory cost (one entry per event), but volume here is low. |

All three algorithms share the same `Algorithm` interface (`Check`, `Adjust`, `Quota`, `Name`). Each is a Lua script under `internal/limiter/lua/*.lua`, embedded into the binary via `//go:embed`. There are no Go-side mutexes; atomicity comes from `EVAL`.

## Why not leaky bucket

Leaky bucket and token bucket are equivalent for our purposes (token bucket is leaky bucket viewed from the other side). Token bucket models the same behavior with cleaner state for a cost-based limiter.

## Why no GCRA

Generic cell rate algorithm gives the smoothest output, but the implementation isn't materially harder than token bucket while the state is less intuitive to debug. Token bucket wins on operational clarity for a portfolio project.
```

- [ ] **Step 3: Write failure-modes doc**

Create `docs/failure-modes.md`:

```markdown
# Throttle — Failure modes

| Failure | Behavior | Configurable? |
|---|---|---|
| Redis unreachable on `Check` | per-rule `on_redis_error`: `fail_open` (allow) or `fail_closed` (deny) | yes |
| Redis unreachable on `Reserve` | bucket already debited; we refund via `Adjust(-cost)` and return 500 | no |
| Redis unreachable on `Reconcile` | 500 to caller. Caller is expected to retry. | no |
| Reservation TTL-expired before `Reconcile` | reconcile is a no-op + warn log; returns 200 (idempotent) | TTL configurable per rule |
| Rule removed between `Check` and `Reconcile` | reconcile is a no-op; reservation is freed | no |
| Config file unparseable on reload | previous config remains active; metric `limiter_config_reload_total{result="error"}` increments; warning logged | no |
| Bucket goes negative after over-reconcile | accepted; the response was already returned to the caller, and Adjust is correct. Future calls deny until refilled | by design |

## Fail-open vs fail-closed — the call

For LLM spend rules, we fail closed: protecting the wallet beats letting traffic through. For low-stakes rules like signup-per-IP, we fail open: a Redis blip should not block legitimate users. **This is a tradeoff, not a best practice.** Document your call in the rule config and revisit when you have data.
```

- [ ] **Step 4: Update README**

Replace `README.md`:

```markdown
# Throttle

Self-hosted, multi-provider AI gateway with a standalone, sub-millisecond rate-limit service in front of it.

> **Status:** Limiter complete. Gateway and dashboard are next plans.

## What this is

The `limiter` binary in this repo is a network-callable rate-limit service. It supports three algorithms (token bucket, fixed window, sliding window log), atomic concurrency via Redis Lua scripts, hot-reloadable YAML rules, per-rule fail-open/fail-closed behavior, and a two-phase pre-flight reservation + post-flight reconciliation API designed for cost-based quotas (e.g., LLM dollar spend).

## Quick start

```bash
docker compose -f deploy/docker-compose.dev.yml up --build

curl -s http://localhost:8081/healthz | jq .

curl -s -X POST http://localhost:8081/v1/check \
  -H 'content-type: application/json' \
  -d '{"key":"demo","rule":"llm_spend_per_minute","cost":0.01}' | jq .

curl -s http://localhost:8081/v1/quota/demo | jq .
```

## API

```
POST /v1/check       { key, rule, cost }    → { allowed, remaining, reset_at_ms, reservation_id, retry_after_ms }
POST /v1/reconcile   { reservation_id, actual_cost } → { ok }
GET  /v1/quota/:key                         → { rules: [{name, remaining, reset_at_ms}] }
GET  /healthz                               → { ok, rule_version }
GET  /metrics  (port 8082)                  → Prometheus exposition
```

## Documentation

- [Architecture](docs/architecture.md)
- [Algorithms](docs/algorithms.md) — and why these three
- [Failure modes](docs/failure-modes.md) — fail-open vs fail-closed
- [Design spec](docs/superpowers/specs/2026-05-01-throttle-design.md)
- [Implementation plan](docs/superpowers/plans/2026-05-01-throttle-limiter.md)

## Benchmarks

To be filled in after running [`loadtest/k6_limiter.js`](loadtest/k6_limiter.js) against a deployed instance from a separate machine.

## License

All rights reserved.
```

- [ ] **Step 5: Commit**

```bash
git add docs/architecture.md docs/algorithms.md docs/failure-modes.md README.md
git commit -m "docs(limiter): architecture, algorithms, failure modes, README"
```

---

## Task 22: Final verification

- [ ] **Step 1: Run the full test suite with race detector**

Run: `make test-race`

Expected: PASS, no data races detected.

- [ ] **Step 2: Run integration tests**

Run: `make test-integration`

Expected: PASS.

- [ ] **Step 3: Run linter**

Run: `make lint`

Expected: no findings, or only acceptable findings (note any in `FUTURE_WORK.md` if intentional).

- [ ] **Step 4: Build the binary**

Run: `make build`

Expected: `bin/limiter` created.

- [ ] **Step 5: Verify the docker-compose stack**

Run: `docker compose -f deploy/docker-compose.dev.yml up --build`

Verify: `curl http://localhost:8081/healthz` and `curl http://localhost:8082/metrics` both succeed.

- [ ] **Step 6: Tag v0.1.0**

```bash
git tag v0.1.0 -m "Throttle limiter v0.1.0: HTTP rate-limit service complete"
```

---

## What is intentionally NOT in this plan

These belong to Plan 2 (gateway) or Plan 3 (dashboard + deploy):

- LLM provider adapters
- API key auth / GitHub OAuth / sessions
- Postgres, `usage_log`, `users`, `api_keys`, `quota_assignments` tables
- `usage_log` ingestion
- Dashboard UI
- Caddy front-proxy config
- Production deployment to the VPS
- **OpenTelemetry traces.** The spec calls for OTel with gateway-propagated headers (§6.7). Without the gateway there is nothing to propagate from. OTel server-side setup belongs to Plan 2 and will be added to the limiter at the same time as the gateway, so the trace context flows end-to-end from day one. Prometheus metrics and structured zerolog logs (the other two pillars in §6.7) are fully covered here.

If any of these creep in during execution, stop and confirm with the user before continuing.
