package algorithms

import (
	"context"
	"fmt"
	"strconv"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/habibalfauzan1/throttle/internal/limiter/lua"
)

type TokenBucketParams struct {
	Capacity     float64
	RefillPerSec float64
	KeyPrefix    string
}

type TokenBucket struct {
	rdb    goredis.Scripter
	params TokenBucketParams
	now    func() time.Time
}

func NewTokenBucket(rdb goredis.Scripter, params TokenBucketParams) *TokenBucket {
	return &TokenBucket{rdb: rdb, params: params, now: time.Now}
}

func (t *TokenBucket) Name() string { return "token_bucket" }

func (t *TokenBucket) bucketKey(key string) string {
	return t.params.KeyPrefix + ":" + key
}

func (t *TokenBucket) Check(ctx context.Context, key string, cost float64) (Decision, error) {
	return t.eval(ctx, key, "check", cost, 0)
}

func (t *TokenBucket) Adjust(ctx context.Context, key string, delta float64) error {
	_, err := t.eval(ctx, key, "adjust", 0, delta)
	return err
}

func (t *TokenBucket) Quota(ctx context.Context, key string) (Decision, error) {
	return t.eval(ctx, key, "quota", 0, 0)
}

func (t *TokenBucket) eval(ctx context.Context, key, mode string, cost, adjustDelta float64) (Decision, error) {
	nowMS := t.now().UnixMilli()
	res, err := lua.TokenBucket.Run(
		ctx,
		t.rdb,
		[]string{t.bucketKey(key)},
		t.params.Capacity,
		t.params.RefillPerSec,
		cost,
		nowMS,
		mode,
		adjustDelta,
	).Slice()
	if err != nil {
		return Decision{}, fmt.Errorf("token_bucket eval: %w", err)
	}
	return parseDecision(res)
}

func parseDecision(res []interface{}) (Decision, error) {
	if len(res) != 3 {
		return Decision{}, fmt.Errorf("unexpected lua result length: %d", len(res))
	}

	allowed, ok := res[0].(int64)
	if !ok {
		return Decision{}, fmt.Errorf("unexpected allowed type: %T", res[0])
	}

	remainingString, ok := res[1].(string)
	if !ok {
		return Decision{}, fmt.Errorf("unexpected remaining type: %T", res[1])
	}
	remaining, err := strconv.ParseFloat(remainingString, 64)
	if err != nil {
		return Decision{}, fmt.Errorf("parse remaining: %w", err)
	}

	resetMS, ok := res[2].(int64)
	if !ok {
		return Decision{}, fmt.Errorf("unexpected reset type: %T", res[2])
	}

	return Decision{
		Allowed:   allowed == 1,
		Remaining: remaining,
		ResetAt:   time.UnixMilli(resetMS),
	}, nil
}
