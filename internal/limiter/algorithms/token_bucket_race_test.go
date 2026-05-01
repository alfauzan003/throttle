package algorithms

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	goredis "github.com/redis/go-redis/v9"
)

func TestTokenBucketConcurrentChecksDoNotOverSpend(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := goredis.NewClient(&goredis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	tb := NewTokenBucket(rdb, TokenBucketParams{
		Capacity:     100,
		RefillPerSec: 0,
		KeyPrefix:    "tb:race",
	})
	tb.now = func() time.Time { return time.Unix(0, 0).UTC() }

	const workers = 200
	const attemptsPerWorker = 20
	const cost = 1.0

	var allowed int64
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < attemptsPerWorker; j++ {
				decision, err := tb.Check(context.Background(), "shared", cost)
				if err != nil {
					t.Errorf("check failed: %v", err)
					return
				}
				if decision.Allowed {
					atomic.AddInt64(&allowed, 1)
				}
			}
		}()
	}
	wg.Wait()

	if allowed != 100 {
		t.Fatalf("want exactly 100 allowed checks, got %d", allowed)
	}
}
