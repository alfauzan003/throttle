package auth

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestCacheHitAndMiss(t *testing.T) {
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

func TestCacheTTLExpiry(t *testing.T) {
	c := NewCache(100, 50*time.Millisecond)
	c.Put("ph-x", &Identity{UserID: 1})
	time.Sleep(80 * time.Millisecond)
	if _, ok := c.Get("ph-x"); ok {
		t.Fatal("expected expiry")
	}
}

func TestCacheInvalidateRemovesEntry(t *testing.T) {
	c := NewCache(100, time.Minute)
	c.Put("ph-y", &Identity{UserID: 1})
	c.Invalidate("ph-y")
	if _, ok := c.Get("ph-y"); ok {
		t.Fatal("expected miss after invalidate")
	}
}

func TestCacheEvictsLRU(t *testing.T) {
	c := NewCache(2, time.Minute)
	c.Put("a", &Identity{UserID: 1})
	c.Put("b", &Identity{UserID: 2})
	_, _ = c.Get("a")
	c.Put("c", &Identity{UserID: 3})
	if _, ok := c.Get("b"); ok {
		t.Fatal("b should have been evicted")
	}
	if _, ok := c.Get("a"); !ok {
		t.Fatal("a should still be present")
	}
}

func TestCacheConcurrentSafe(t *testing.T) {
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

func TestCacheListenInvalidations(t *testing.T) {
	c := NewCache(10, time.Minute)
	c.Put("ph-1", &Identity{UserID: 1})
	c.Put("ph-2", &Identity{UserID: 2})

	listener := &stubListener{
		notifications: []string{"ph-1"},
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan error, 1)
	go func() {
		done <- c.ListenInvalidations(ctx, listener)
	}()

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if _, ok := c.Get("ph-1"); !ok {
			cancel()
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	if _, ok := c.Get("ph-1"); ok {
		t.Fatal("expected invalidated key to be removed")
	}
	if _, ok := c.Get("ph-2"); !ok {
		t.Fatal("expected unrelated key to remain")
	}

	if err := <-done; err != nil {
		t.Fatalf("listen invalidations returned error: %v", err)
	}
}

func TestCacheListenInvalidationsReturnsListenerError(t *testing.T) {
	c := NewCache(10, time.Minute)
	wantErr := errors.New("listener failed")
	listener := &stubListener{err: wantErr}

	err := c.ListenInvalidations(context.Background(), listener)
	if !errors.Is(err, wantErr) {
		t.Fatalf("want %v, got %v", wantErr, err)
	}
}

type atomicWG struct{ n atomic.Int32 }

func (w *atomicWG) Add(n int) { w.n.Add(int32(n)) }
func (w *atomicWG) Done()     { w.n.Add(-1) }
func (w *atomicWG) Wait() {
	for w.n.Load() > 0 {
		time.Sleep(time.Millisecond)
	}
}

type stubListener struct {
	notifications []string
	err           error
}

func (s *stubListener) Wait(ctx context.Context) (string, error) {
	if s.err != nil {
		return "", s.err
	}
	if len(s.notifications) > 0 {
		n := s.notifications[0]
		s.notifications = s.notifications[1:]
		return n, nil
	}
	<-ctx.Done()
	return "", ctx.Err()
}
