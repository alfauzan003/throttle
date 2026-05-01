package usage_writer

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/habibalfauzan1/throttle/internal/store/postgres"
)

type stubInserter struct {
	mu      sync.Mutex
	rows    []postgres.InsertUsageLogParams
	blockCh chan struct{}
	err     error
}

func (s *stubInserter) InsertUsageLog(ctx context.Context, row postgres.InsertUsageLogParams) error {
	if s.blockCh != nil {
		<-s.blockCh
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rows = append(s.rows, row)
	return s.err
}

func (s *stubInserter) rowCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.rows)
}

func TestWriterWriteAsync_PersistsRows(t *testing.T) {
	t.Parallel()

	inserter := &stubInserter{}
	writer := New(inserter, Config{Buffer: 4, Workers: 1})
	defer writer.Close()

	ok := writer.WriteAsync(postgres.InsertUsageLogParams{
		ApiKeyID:     1,
		UserID:       2,
		Model:        "groq/llama-3.3-70b",
		InputTokens:  10,
		OutputTokens: 5,
		CostUsd:      0.12,
		Status:       "ok",
		LatencyMs:    42,
	})
	if !ok {
		t.Fatal("expected row to be accepted")
	}

	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		if inserter.rowCount() == 1 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("writer did not persist row before deadline")
}

func TestWriterWriteAsync_DropsWhenBufferFull(t *testing.T) {
	t.Parallel()

	blockCh := make(chan struct{})
	inserter := &stubInserter{blockCh: blockCh}
	writer := New(inserter, Config{Buffer: 1, Workers: 1})
	defer func() {
		close(blockCh)
		writer.Close()
	}()

	if !writer.WriteAsync(postgres.InsertUsageLogParams{ApiKeyID: 1}) {
		t.Fatal("first write should be accepted")
	}
	if !writer.WriteAsync(postgres.InsertUsageLogParams{ApiKeyID: 2}) {
		t.Fatal("second write should be accepted into buffer")
	}
	if writer.WriteAsync(postgres.InsertUsageLogParams{ApiKeyID: 3}) {
		t.Fatal("third write should be dropped")
	}
	if writer.Dropped() != 1 {
		t.Fatalf("want 1 dropped row, got %d", writer.Dropped())
	}
}

func TestWriterWorker_ContinuesAfterInsertError(t *testing.T) {
	t.Parallel()

	inserter := &stubInserter{err: errors.New("boom")}
	writer := New(inserter, Config{Buffer: 2, Workers: 1})
	defer writer.Close()

	if !writer.WriteAsync(postgres.InsertUsageLogParams{ApiKeyID: 1}) {
		t.Fatal("expected write to be accepted")
	}

	time.Sleep(50 * time.Millisecond)
	inserter.err = nil

	if !writer.WriteAsync(postgres.InsertUsageLogParams{ApiKeyID: 2}) {
		t.Fatal("expected second write to be accepted")
	}

	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		if inserter.rowCount() == 2 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("worker did not continue after insert error")
}
