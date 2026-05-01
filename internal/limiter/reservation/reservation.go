package reservation

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/google/uuid"

	"github.com/habibalfauzan1/throttle/internal/limiter/lua"
)

type Record struct {
	ID           string    `json:"id"`
	Key          string    `json:"key"`
	Rule         string    `json:"rule"`
	ReservedCost float64   `json:"reserved_cost"`
	CreatedAt    time.Time `json:"created_at"`
}

type Store struct {
	rdb redisClient
}

type redisClient interface {
	goredis.Scripter
	Set(ctx context.Context, key string, value interface{}, expiration time.Duration) *goredis.StatusCmd
}

func New(rdb redisClient) *Store {
	return &Store{rdb: rdb}
}

func (s *Store) key(id string) string {
	return "reservation:" + id
}

func (s *Store) Reserve(ctx context.Context, key, rule string, reservedCost float64, ttl time.Duration) (Record, error) {
	record := Record{
		ID:           uuid.NewString(),
		Key:          key,
		Rule:         rule,
		ReservedCost: reservedCost,
		CreatedAt:    time.Now().UTC(),
	}

	payload, err := json.Marshal(record)
	if err != nil {
		return Record{}, fmt.Errorf("marshal reservation: %w", err)
	}

	if err := s.rdb.Set(ctx, s.key(record.ID), payload, ttl).Err(); err != nil {
		return Record{}, fmt.Errorf("set reservation: %w", err)
	}

	return record, nil
}

func (s *Store) Take(ctx context.Context, id string) (*Record, error) {
	res, err := lua.ReservationTake.Run(ctx, s.rdb, []string{s.key(id)}).Slice()
	if err != nil {
		return nil, fmt.Errorf("take reservation: %w", err)
	}
	if len(res) != 2 {
		return nil, fmt.Errorf("unexpected reservation result length: %d", len(res))
	}
	found, ok := res[0].(int64)
	if !ok {
		return nil, fmt.Errorf("unexpected reservation found type: %T", res[0])
	}
	if found == 0 {
		return nil, nil
	}
	payload, ok := res[1].(string)
	if !ok {
		return nil, fmt.Errorf("unexpected reservation payload type: %T", res[1])
	}

	var record Record
	if err := json.Unmarshal([]byte(payload), &record); err != nil {
		return nil, fmt.Errorf("unmarshal reservation: %w", err)
	}

	return &record, nil
}
