package algorithms

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	goredis "github.com/redis/go-redis/v9"
)

func newTestBucket(t *testing.T, capacity, refillPerSec float64) (*TokenBucket, *miniredis.Miniredis, *time.Time) {
	t.Helper()

	mr := miniredis.RunT(t)
	rdb := goredis.NewClient(&goredis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	tb := NewTokenBucket(rdb, TokenBucketParams{
		Capacity:     capacity,
		RefillPerSec: refillPerSec,
		KeyPrefix:    "tb:test",
	})
	currentTime := time.Unix(0, 0).UTC()
	tb.now = func() time.Time {
		return currentTime
	}

	return tb, mr, &currentTime
}

func TestTokenBucketName(t *testing.T) {
	tb, _, _ := newTestBucket(t, 10, 1)
	if tb.Name() != "token_bucket" {
		t.Fatalf("want token_bucket, got %q", tb.Name())
	}
}

func TestTokenBucketAllowsWithinCapacity(t *testing.T) {
	tb, _, _ := newTestBucket(t, 10, 0)
	decision, err := tb.Check(context.Background(), "k", 3)
	if err != nil {
		t.Fatal(err)
	}
	if !decision.Allowed {
		t.Fatal("expected request to be allowed")
	}
	if !approxEq(decision.Remaining, 7) {
		t.Fatalf("want remaining=7, got %v", decision.Remaining)
	}
}

func TestTokenBucketDeniesWhenExceedingCapacity(t *testing.T) {
	tb, _, _ := newTestBucket(t, 10, 0)
	ctx := context.Background()

	if _, err := tb.Check(ctx, "k", 7); err != nil {
		t.Fatal(err)
	}

	decision, err := tb.Check(ctx, "k", 5)
	if err != nil {
		t.Fatal(err)
	}
	if decision.Allowed {
		t.Fatal("expected request to be denied")
	}
	if !approxEq(decision.Remaining, 3) {
		t.Fatalf("want remaining=3, got %v", decision.Remaining)
	}
}

func TestTokenBucketRefillsOverTime(t *testing.T) {
	tb, mr, currentTime := newTestBucket(t, 10, 1)
	ctx := context.Background()

	if _, err := tb.Check(ctx, "k", 10); err != nil {
		t.Fatal(err)
	}

	mr.FastForward(5 * time.Second)
	*currentTime = currentTime.Add(5 * time.Second)

	decision, err := tb.Quota(ctx, "k")
	if err != nil {
		t.Fatal(err)
	}
	if !approxEq(decision.Remaining, 5) {
		t.Fatalf("want remaining~=5, got %v", decision.Remaining)
	}
}

func TestTokenBucketAdjustRefundsNegativeDelta(t *testing.T) {
	tb, _, _ := newTestBucket(t, 10, 0)
	ctx := context.Background()

	if _, err := tb.Check(ctx, "k", 5); err != nil {
		t.Fatal(err)
	}
	if err := tb.Adjust(ctx, "k", -2); err != nil {
		t.Fatal(err)
	}

	decision, err := tb.Quota(ctx, "k")
	if err != nil {
		t.Fatal(err)
	}
	if !approxEq(decision.Remaining, 7) {
		t.Fatalf("want remaining=7, got %v", decision.Remaining)
	}
}

func TestTokenBucketAllowsNegativeBalanceOnOverDebit(t *testing.T) {
	tb, _, _ := newTestBucket(t, 10, 0)
	ctx := context.Background()

	if _, err := tb.Check(ctx, "k", 5); err != nil {
		t.Fatal(err)
	}
	if err := tb.Adjust(ctx, "k", 10); err != nil {
		t.Fatal(err)
	}

	decision, err := tb.Quota(ctx, "k")
	if err != nil {
		t.Fatal(err)
	}
	if !approxEq(decision.Remaining, -5) {
		t.Fatalf("want remaining=-5, got %v", decision.Remaining)
	}
}

func approxEq(a, b float64) bool {
	diff := a - b
	if diff < 0 {
		diff = -diff
	}
	return diff < 1e-9
}
