package algorithms

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	goredis "github.com/redis/go-redis/v9"
)

func newTestFixedWindow(t *testing.T, max float64, windowSeconds int) (*FixedWindow, *miniredis.Miniredis, *time.Time) {
	t.Helper()

	mr := miniredis.RunT(t)
	rdb := goredis.NewClient(&goredis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	fw := NewFixedWindow(rdb, FixedWindowParams{
		Max:           max,
		WindowSeconds: windowSeconds,
		KeyPrefix:     "fw:test",
	})
	currentTime := time.Unix(0, 0).UTC()
	fw.now = func() time.Time { return currentTime }

	return fw, mr, &currentTime
}

func TestFixedWindowDeniesAfterLimit(t *testing.T) {
	fw, _, _ := newTestFixedWindow(t, 2, 60)
	ctx := context.Background()

	for i := 0; i < 2; i++ {
		decision, err := fw.Check(ctx, "k", 1)
		if err != nil {
			t.Fatal(err)
		}
		if !decision.Allowed {
			t.Fatalf("request %d unexpectedly denied", i+1)
		}
	}

	decision, err := fw.Check(ctx, "k", 1)
	if err != nil {
		t.Fatal(err)
	}
	if decision.Allowed {
		t.Fatal("expected third request to be denied")
	}
}

func TestFixedWindowResetsAfterWindow(t *testing.T) {
	fw, mr, currentTime := newTestFixedWindow(t, 1, 60)
	ctx := context.Background()

	if _, err := fw.Check(ctx, "k", 1); err != nil {
		t.Fatal(err)
	}
	mr.FastForward(61 * time.Second)
	*currentTime = currentTime.Add(61 * time.Second)

	decision, err := fw.Check(ctx, "k", 1)
	if err != nil {
		t.Fatal(err)
	}
	if !decision.Allowed {
		t.Fatal("expected request after window reset to be allowed")
	}
}
