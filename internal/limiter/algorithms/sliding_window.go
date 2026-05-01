package algorithms

import (
	"context"
	"fmt"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/google/uuid"

	"github.com/habibalfauzan1/throttle/internal/limiter/lua"
)

type SlidingWindowParams struct {
	Max           int
	WindowSeconds int
	KeyPrefix     string
}

type SlidingWindow struct {
	rdb    goredis.Scripter
	params SlidingWindowParams
	now    func() time.Time
}

func NewSlidingWindow(rdb goredis.Scripter, params SlidingWindowParams) *SlidingWindow {
	return &SlidingWindow{rdb: rdb, params: params, now: time.Now}
}

func (s *SlidingWindow) Name() string { return "sliding_window" }

func (s *SlidingWindow) bucketKey(key string) string {
	return s.params.KeyPrefix + ":" + key
}

func (s *SlidingWindow) Check(ctx context.Context, key string, cost float64) (Decision, error) {
	return s.eval(ctx, key, "check", cost)
}

func (s *SlidingWindow) Adjust(ctx context.Context, key string, delta float64) error {
	_, err := s.eval(ctx, key, "adjust", delta)
	return err
}

func (s *SlidingWindow) Quota(ctx context.Context, key string) (Decision, error) {
	return s.eval(ctx, key, "quota", 0)
}

func (s *SlidingWindow) eval(ctx context.Context, key, mode string, cost float64) (Decision, error) {
	res, err := lua.SlidingWindow.Run(
		ctx,
		s.rdb,
		[]string{s.bucketKey(key)},
		s.params.Max,
		s.params.WindowSeconds,
		cost,
		s.now().UnixMilli(),
		mode,
		uuid.NewString(),
	).Slice()
	if err != nil {
		return Decision{}, fmt.Errorf("sliding_window eval: %w", err)
	}
	return parseDecision(res)
}
