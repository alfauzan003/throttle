package algorithms

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/habibalfauzan1/throttle/internal/limiter/config"
)

var ErrUnknownAlgorithm = errors.New("unknown algorithm")

type Decision struct {
	Allowed   bool
	Remaining float64
	ResetAt   time.Time
}

type Algorithm interface {
	Name() string
	Check(ctx context.Context, key string, cost float64) (Decision, error)
	Adjust(ctx context.Context, key string, delta float64) error
	Quota(ctx context.Context, key string) (Decision, error)
}

type Registry struct {
	algorithms map[string]Algorithm
}

func (r *Registry) Get(ruleName string) (Algorithm, bool) {
	alg, ok := r.algorithms[ruleName]
	return alg, ok
}

func (r *Registry) Names() []string {
	names := make([]string, 0, len(r.algorithms))
	for name := range r.algorithms {
		names = append(names, name)
	}
	return names
}

func BuildRegistry(rdb goredis.Scripter, cfg *config.Config) (*Registry, error) {
	registry := &Registry{algorithms: make(map[string]Algorithm, len(cfg.Rules))}

	for name, rule := range cfg.Rules {
		switch rule.Algorithm {
		case config.AlgoTokenBucket:
			registry.algorithms[name] = NewTokenBucket(rdb, TokenBucketParams{
				Capacity:     rule.Capacity,
				RefillPerSec: rule.RefillPerSecond,
				KeyPrefix:    "tb:" + name,
			})
		case config.AlgoFixedWindow:
			registry.algorithms[name] = NewFixedWindow(rdb, FixedWindowParams{
				Max:           float64(rule.Max),
				WindowSeconds: rule.WindowSeconds,
				KeyPrefix:     "fw:" + name,
			})
		case config.AlgoSlidingWindow:
			registry.algorithms[name] = NewSlidingWindow(rdb, SlidingWindowParams{
				Max:           rule.Max,
				WindowSeconds: rule.WindowSeconds,
				KeyPrefix:     "sw:" + name,
			})
		default:
			return nil, fmt.Errorf("%w: %s", ErrUnknownAlgorithm, rule.Algorithm)
		}
	}

	return registry, nil
}

type AtomicRegistry struct {
	ptr atomic.Pointer[Registry]
}

func (a *AtomicRegistry) Store(reg *Registry) {
	a.ptr.Store(reg)
}

func (a *AtomicRegistry) Load() *Registry {
	return a.ptr.Load()
}
