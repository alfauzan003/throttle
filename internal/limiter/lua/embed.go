package lua

import (
	_ "embed"

	"github.com/redis/go-redis/v9"
)

//go:embed token_bucket.lua
var tokenBucketSrc string

//go:embed fixed_window.lua
var fixedWindowSrc string

//go:embed sliding_window.lua
var slidingWindowSrc string

//go:embed reservation_take.lua
var reservationTakeSrc string

var (
	TokenBucket     = redis.NewScript(tokenBucketSrc)
	FixedWindow     = redis.NewScript(fixedWindowSrc)
	SlidingWindow   = redis.NewScript(slidingWindowSrc)
	ReservationTake = redis.NewScript(reservationTakeSrc)
)
