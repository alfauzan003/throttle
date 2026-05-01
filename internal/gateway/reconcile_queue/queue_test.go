package reconcile_queue

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

type stubReconciler struct {
	mu       sync.Mutex
	calls    []Item
	failures int
}

func (s *stubReconciler) Reconcile(ctx context.Context, reservationID string, actualCost float64) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.calls = append(s.calls, Item{ReservationID: reservationID, ActualCost: actualCost})
	if s.failures > 0 {
		s.failures--
		return errors.New("temporary failure")
	}
	return nil
}

func (s *stubReconciler) callCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.calls)
}

func TestQueueEnqueueAndDrain_RetainsFailedThenDeletesOnSuccess(t *testing.T) {
	t.Parallel()

	queue, err := Open(filepath.Join(t.TempDir(), "queue.db"), Config{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = queue.Close()
	}()

	if err := queue.Enqueue("res_1", 0.12); err != nil {
		t.Fatal(err)
	}

	client := &stubReconciler{failures: 1}
	if err := queue.Drain(context.Background(), client); err != nil {
		t.Fatal(err)
	}

	count, err := queue.Len()
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("want 1 queued item after failed drain, got %d", count)
	}

	if err := queue.Drain(context.Background(), client); err != nil {
		t.Fatal(err)
	}

	count, err = queue.Len()
	if err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("want empty queue after successful drain, got %d", count)
	}
	if client.callCount() != 2 {
		t.Fatalf("want 2 reconcile attempts, got %d", client.callCount())
	}
}

func TestQueueStart_PeriodicallyFlushes(t *testing.T) {
	t.Parallel()

	queue, err := Open(filepath.Join(t.TempDir(), "queue.db"), Config{FlushInterval: 10 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = queue.Close()
	}()

	if err := queue.Enqueue("res_2", 0.33); err != nil {
		t.Fatal(err)
	}

	client := &stubReconciler{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	queue.Start(ctx, client)

	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		count, err := queue.Len()
		if err != nil {
			t.Fatal(err)
		}
		if count == 0 {
			if client.callCount() == 0 {
				t.Fatal("expected at least one reconcile attempt")
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}

	t.Fatal("queue did not flush before deadline")
}
