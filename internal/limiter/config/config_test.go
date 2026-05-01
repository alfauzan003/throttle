package config

import "testing"

func TestValidateTokenBucketDefaultsReservationTTL(t *testing.T) {
	cfg := &Config{
		Rules: map[string]Rule{
			"spend": {
				Algorithm:       AlgoTokenBucket,
				Capacity:        1,
				RefillPerSecond: 0.1,
				OnRedisError:    FailClosed,
			},
		},
	}

	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	if got := cfg.Rules["spend"].ReservationTTLSeconds; got != 60 {
		t.Fatalf("want default reservation ttl 60, got %d", got)
	}
}

func TestValidateRejectsUnknownRedisErrorMode(t *testing.T) {
	cfg := &Config{
		Rules: map[string]Rule{
			"signup": {
				Algorithm:     AlgoFixedWindow,
				Max:           5,
				WindowSeconds: 60,
				OnRedisError:  "sometimes",
			},
		},
	}

	if err := cfg.Validate(); err == nil {
		t.Fatal("expected validation error for invalid on_redis_error")
	}
}
