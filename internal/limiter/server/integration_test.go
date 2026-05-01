//go:build integration

package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	goredis "github.com/redis/go-redis/v9"
	"github.com/rs/zerolog"
	tcredis "github.com/testcontainers/testcontainers-go/modules/redis"

	"github.com/habibalfauzan1/throttle/internal/limiter/algorithms"
	"github.com/habibalfauzan1/throttle/internal/limiter/config"
	"github.com/habibalfauzan1/throttle/internal/limiter/observability"
	"github.com/habibalfauzan1/throttle/internal/limiter/reservation"
)

func TestIntegration_CheckThenReconcileAgainstRealRedis(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	c, err := runRedisContainer(ctx)
	if err != nil {
		if dockerUnavailable(err) {
			t.Skipf("integration test requires a supported Docker environment: %v", err)
		}
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Terminate(ctx) })

	endpoint, err := c.ConnectionString(ctx)
	if err != nil {
		t.Fatal(err)
	}
	opts, err := goredis.ParseURL(endpoint)
	if err != nil {
		t.Fatal(err)
	}
	rdb := goredis.NewClient(opts)
	t.Cleanup(func() { _ = rdb.Close() })

	cfg := &config.Config{
		Version: "integration",
		Rules: map[string]config.Rule{
			"spend": {
				Algorithm:             config.AlgoTokenBucket,
				Capacity:              1.0,
				RefillPerSecond:       0,
				ReservationTTLSeconds: 60,
				OnRedisError:          config.FailClosed,
			},
		},
	}
	registry, err := algorithms.BuildRegistry(rdb, cfg)
	if err != nil {
		t.Fatal(err)
	}

	srv := New(rdb, zerolog.Nop(), reservation.New(rdb), observability.NewMetrics(prometheus.NewRegistry()))
	srv.SwapConfig(cfg, registry)

	body, _ := json.Marshal(CheckRequest{Key: "u", Rule: "spend", Cost: 0.5})
	req := httptest.NewRequest("POST", "/v1/check", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}

	var checkResp CheckResponse
	if err := json.NewDecoder(rec.Body).Decode(&checkResp); err != nil {
		t.Fatal(err)
	}
	if !checkResp.Allowed || checkResp.ReservationID == "" {
		t.Fatalf("unexpected check response: %+v", checkResp)
	}

	body, _ = json.Marshal(ReconcileRequest{ReservationID: checkResp.ReservationID, ActualCost: 0.3})
	req = httptest.NewRequest("POST", "/v1/reconcile", bytes.NewReader(body))
	rec = httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("reconcile status=%d body=%s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest("GET", "/v1/quota/u", nil)
	rec = httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("quota status=%d body=%s", rec.Code, rec.Body.String())
	}

	var quotaResp QuotaResponse
	if err := json.NewDecoder(rec.Body).Decode(&quotaResp); err != nil {
		t.Fatal(err)
	}

	for _, rule := range quotaResp.Rules {
		if rule.Name == "spend" {
			if diff := rule.Remaining - 0.7; diff < -1e-9 || diff > 1e-9 {
				t.Fatalf("want remaining=0.7 after refund, got %v", rule.Remaining)
			}
			return
		}
	}

	t.Fatal("spend rule missing from quota response")
}

func runRedisContainer(ctx context.Context) (container *tcredis.RedisContainer, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("start redis container: %v", recovered)
		}
	}()

	return tcredis.Run(ctx, "redis:7-alpine")
}

func dockerUnavailable(err error) bool {
	message := err.Error()
	return strings.Contains(message, "rootless Docker is not supported on Windows") ||
		strings.Contains(message, "Cannot connect to the Docker daemon") ||
		strings.Contains(message, "Docker Desktop is not running") ||
		strings.Contains(message, "no Docker client strategy found")
}
