package algorithms

import (
	"context"
	"fmt"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/google/uuid"

	"github.com/habibalfauzan1/throttle/internal/limiter/lua"
)

type FixedWindowParams struct {
	Max           float64
	WindowSeconds int
	KeyPrefix     string
}

type FixedWindow struct {
	rdb    goredis.Scripter
	params FixedWindowParams
	now    func() time.Time
}

func NewFixedWindow(rdb goredis.Scripter, params FixedWindowParams) *FixedWindow {
	return &FixedWindow{rdb: rdb, params: params, now: time.Now}
}

func (f *FixedWindow) Name() string { return "fixed_window" }

func (f *FixedWindow) bucketKey(key string) string {
	return f.params.KeyPrefix + ":" + key
}

func (f *FixedWindow) Check(ctx context.Context, key string, cost float64) (Decision, error) {
	return f.eval(ctx, key, "check", cost, 0)
}

func (f *FixedWindow) Adjust(ctx context.Context, key string, delta float64) error {
	_, err := f.eval(ctx, key, "adjust", 0, delta)
	return err
}

func (f *FixedWindow) Quota(ctx context.Context, key string) (Decision, error) {
	return f.eval(ctx, key, "quota", 0, 0)
}

func (f *FixedWindow) eval(ctx context.Context, key, mode string, cost, delta float64) (Decision, error) {
	res, err := lua.FixedWindow.Run(
		ctx,
		f.rdb,
		[]string{f.bucketKey(key)},
		f.params.Max,
		f.params.WindowSeconds,
		cost,
		f.now().UnixMilli(),
		mode,
		delta,
		uuid.NewString(),
	).Slice()
	if err != nil {
		return Decision{}, fmt.Errorf("fixed_window eval: %w", err)
	}

	return parseDecision(res)
}
