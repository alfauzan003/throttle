package reconcile_queue

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	bolt "go.etcd.io/bbolt"
)

const bucketName = "reconcile_queue"

type Config struct {
	FlushInterval time.Duration
}

type Item struct {
	ReservationID string    `json:"reservation_id"`
	ActualCost    float64   `json:"actual_cost"`
	CreatedAt     time.Time `json:"created_at"`
}

type Reconciler interface {
	Reconcile(ctx context.Context, reservationID string, actualCost float64) error
}

type Queue struct {
	db            *bolt.DB
	flushInterval time.Duration
	startOnce     sync.Once
}

func Open(path string, cfg Config) (*Queue, error) {
	if cfg.FlushInterval == 0 {
		cfg.FlushInterval = 5 * time.Second
	}

	db, err := bolt.Open(path, 0o600, &bolt.Options{Timeout: time.Second})
	if err != nil {
		return nil, fmt.Errorf("open queue db: %w", err)
	}

	if err := db.Update(func(tx *bolt.Tx) error {
		_, err := tx.CreateBucketIfNotExists([]byte(bucketName))
		return err
	}); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("create queue bucket: %w", err)
	}

	return &Queue{db: db, flushInterval: cfg.FlushInterval}, nil
}

func (q *Queue) Enqueue(reservationID string, actualCost float64) error {
	item := Item{
		ReservationID: reservationID,
		ActualCost:    actualCost,
		CreatedAt:     time.Now().UTC(),
	}
	raw, err := json.Marshal(item)
	if err != nil {
		return fmt.Errorf("marshal queue item: %w", err)
	}

	return q.db.Update(func(tx *bolt.Tx) error {
		return tx.Bucket([]byte(bucketName)).Put([]byte(reservationID), raw)
	})
}

func (q *Queue) Drain(ctx context.Context, client Reconciler) error {
	var items []Item
	if err := q.db.View(func(tx *bolt.Tx) error {
		return tx.Bucket([]byte(bucketName)).ForEach(func(k, v []byte) error {
			var item Item
			if err := json.Unmarshal(v, &item); err != nil {
				return err
			}
			items = append(items, item)
			return nil
		})
	}); err != nil {
		return fmt.Errorf("load queue items: %w", err)
	}

	for _, item := range items {
		if err := client.Reconcile(ctx, item.ReservationID, item.ActualCost); err != nil {
			continue
		}
		if err := q.db.Update(func(tx *bolt.Tx) error {
			return tx.Bucket([]byte(bucketName)).Delete([]byte(item.ReservationID))
		}); err != nil {
			return fmt.Errorf("delete drained item: %w", err)
		}
	}

	return nil
}

func (q *Queue) Start(ctx context.Context, client Reconciler) {
	q.startOnce.Do(func() {
		go func() {
			ticker := time.NewTicker(q.flushInterval)
			defer ticker.Stop()

			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					_ = q.Drain(ctx, client)
				}
			}
		}()
	})
}

func (q *Queue) Len() (int, error) {
	count := 0
	err := q.db.View(func(tx *bolt.Tx) error {
		return tx.Bucket([]byte(bucketName)).ForEach(func(_, _ []byte) error {
			count++
			return nil
		})
	})
	return count, err
}

func (q *Queue) Close() error {
	return q.db.Close()
}
