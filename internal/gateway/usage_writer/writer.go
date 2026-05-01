package usage_writer

import (
	"context"
	"sync"
	"sync/atomic"

	"github.com/habibalfauzan1/throttle/internal/store/postgres"
)

type Inserter interface {
	InsertUsageLog(ctx context.Context, row postgres.InsertUsageLogParams) error
}

type Config struct {
	Buffer  int
	Workers int
}

type Writer struct {
	inserter  Inserter
	queue     chan postgres.InsertUsageLogParams
	dropped   atomic.Uint64
	wg        sync.WaitGroup
	closeOnce sync.Once
}

func New(inserter Inserter, cfg Config) *Writer {
	if cfg.Buffer <= 0 {
		cfg.Buffer = 128
	}
	if cfg.Workers <= 0 {
		cfg.Workers = 1
	}

	w := &Writer{
		inserter: inserter,
		queue:    make(chan postgres.InsertUsageLogParams, cfg.Buffer+cfg.Workers),
	}
	w.wg.Add(cfg.Workers)
	for i := 0; i < cfg.Workers; i++ {
		go w.worker()
	}
	return w
}

func (w *Writer) WriteAsync(row postgres.InsertUsageLogParams) bool {
	select {
	case w.queue <- row:
		return true
	default:
		w.dropped.Add(1)
		return false
	}
}

func (w *Writer) Dropped() uint64 {
	return w.dropped.Load()
}

func (w *Writer) Close() {
	w.closeOnce.Do(func() {
		close(w.queue)
		w.wg.Wait()
	})
}

func (w *Writer) worker() {
	defer w.wg.Done()
	for row := range w.queue {
		_ = w.inserter.InsertUsageLog(context.Background(), row)
	}
}
