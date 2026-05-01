package config

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

type Algorithm string

const (
	AlgoTokenBucket   Algorithm = "token_bucket"
	AlgoFixedWindow   Algorithm = "fixed_window"
	AlgoSlidingWindow Algorithm = "sliding_window"
)

type RedisErrorMode string

const (
	FailOpen   RedisErrorMode = "fail_open"
	FailClosed RedisErrorMode = "fail_closed"
)

type Rule struct {
	Algorithm             Algorithm      `yaml:"algorithm"`
	Capacity              float64        `yaml:"capacity"`
	RefillPerSecond       float64        `yaml:"refill_per_second"`
	Max                   int            `yaml:"max"`
	WindowSeconds         int            `yaml:"window_seconds"`
	ReservationTTLSeconds int            `yaml:"reservation_ttl_seconds"`
	OnRedisError          RedisErrorMode `yaml:"on_redis_error"`
}

type Config struct {
	Version string          `yaml:"-"`
	Rules   map[string]Rule `yaml:"rules"`
}

func Load(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}

	var cfg Config
	if err := yaml.Unmarshal(b, &cfg); err != nil {
		return nil, fmt.Errorf("parse yaml: %w", err)
	}

	if err := cfg.Validate(); err != nil {
		return nil, err
	}

	cfg.Version = hashRules(cfg.Rules)
	return &cfg, nil
}

func (c *Config) Validate() error {
	if len(c.Rules) == 0 {
		return fmt.Errorf("config must contain at least one rule")
	}

	for name, rule := range c.Rules {
		if strings.TrimSpace(name) == "" {
			return fmt.Errorf("rule name cannot be empty")
		}
		if rule.OnRedisError != FailOpen && rule.OnRedisError != FailClosed {
			return fmt.Errorf("rule %s: on_redis_error must be fail_open or fail_closed", name)
		}

		switch rule.Algorithm {
		case AlgoTokenBucket:
			if rule.Capacity <= 0 {
				return fmt.Errorf("rule %s: capacity must be > 0", name)
			}
			if rule.RefillPerSecond < 0 {
				return fmt.Errorf("rule %s: refill_per_second must be >= 0", name)
			}
			if rule.ReservationTTLSeconds <= 0 {
				rule.ReservationTTLSeconds = 60
				c.Rules[name] = rule
			}
		case AlgoFixedWindow, AlgoSlidingWindow:
			if rule.WindowSeconds <= 0 {
				return fmt.Errorf("rule %s: window_seconds must be > 0", name)
			}
			if rule.Max <= 0 {
				return fmt.Errorf("rule %s: max must be > 0", name)
			}
		default:
			return fmt.Errorf("rule %s: unknown algorithm %q", name, rule.Algorithm)
		}
	}

	return nil
}

func hashRules(rules map[string]Rule) string {
	keys := make([]string, 0, len(rules))
	for name := range rules {
		keys = append(keys, name)
	}
	sort.Strings(keys)

	var b strings.Builder
	for _, name := range keys {
		rule := rules[name]
		fmt.Fprintf(
			&b,
			"%s|%s|%f|%f|%d|%d|%d|%s\n",
			name,
			rule.Algorithm,
			rule.Capacity,
			rule.RefillPerSecond,
			rule.Max,
			rule.WindowSeconds,
			rule.ReservationTTLSeconds,
			rule.OnRedisError,
		)
	}

	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:8])
}
