package algorithms

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	goredis "github.com/redis/go-redis/v9"
)

func newTestSlidingWindow(t *testing.T, max, windowSeconds int) (*SlidingWindow, *miniredis.Miniredis, *time.Time) {
	t.Helper()

	mr := miniredis.RunT(t)
	rdb := goredis.NewClient(&goredis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	sw := NewSlidingWindow(rdb, SlidingWindowParams{
		Max:           max,
		WindowSeconds: windowSeconds,
		KeyPrefix:     "sw:test",
	})
	currentTime := time.Unix(0, 0).UTC()
	sw.now = func() time.Time { return currentTime }

	return sw, mr, &currentTime
}

func TestSlidingWindowDeniesAfterLimit(t *testing.T) {
	sw, _, _ := newTestSlidingWindow(t, 2, 60)
	ctx := context.Background()

	for i := 0; i < 2; i++ {
		decision, err := sw.Check(ctx, "k", 1)
		if err != nil {
			t.Fatal(err)
		}
		if !decision.Allowed {
			t.Fatalf("request %d unexpectedly denied", i+1)
		}
	}

	decision, err := sw.Check(ctx, "k", 1)
	if err != nil {
		t.Fatal(err)
	}
	if decision.Allowed {
		t.Fatal("expected third request to be denied")
	}
}

func TestSlidingWindowExpiresEventsAfterWindow(t *testing.T) {
	sw, mr, currentTime := newTestSlidingWindow(t, 1, 60)
	ctx := context.Background()

	if _, err := sw.Check(ctx, "k", 1); err != nil {
		t.Fatal(err)
	}

	mr.FastForward(61 * time.Second)
	*currentTime = currentTime.Add(61 * time.Second)

	decision, err := sw.Check(ctx, "k", 1)
	if err != nil {
		t.Fatal(err)
	}
	if !decision.Allowed {
		t.Fatal("expected request after window expiry to be allowed")
	}
}
