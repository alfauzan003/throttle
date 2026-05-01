package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/prometheus/client_golang/prometheus"
	goredis "github.com/redis/go-redis/v9"
	"github.com/rs/zerolog"

	"github.com/habibalfauzan1/throttle/internal/limiter/algorithms"
	"github.com/habibalfauzan1/throttle/internal/limiter/config"
	"github.com/habibalfauzan1/throttle/internal/limiter/observability"
	"github.com/habibalfauzan1/throttle/internal/limiter/reservation"
)

func newTestServer(t *testing.T) (*Server, *miniredis.Miniredis) {
	t.Helper()

	mr := miniredis.RunT(t)
	rdb := goredis.NewClient(&goredis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	cfg := &config.Config{
		Version: "test-version",
		Rules: map[string]config.Rule{
			"spend": {
				Algorithm:             config.AlgoTokenBucket,
				Capacity:              1.0,
				RefillPerSecond:       0,
				ReservationTTLSeconds: 60,
				OnRedisError:          config.FailClosed,
			},
			"signup": {
				Algorithm:     config.AlgoFixedWindow,
				Max:           2,
				WindowSeconds: 60,
				OnRedisError:  config.FailOpen,
			},
		},
	}

	registry, err := algorithms.BuildRegistry(rdb, cfg)
	if err != nil {
		t.Fatal(err)
	}

	srv := New(rdb, zerolog.Nop(), reservation.New(rdb), observability.NewMetrics(prometheus.NewRegistry()))
	srv.SwapConfig(cfg, registry)
	return srv, mr
}

func TestHealthzIncludesRuleVersion(t *testing.T) {
	srv, _ := newTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d", rec.Code)
	}

	var payload map[string]any
	if err := json.NewDecoder(rec.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	if payload["rule_version"] != "test-version" {
		t.Fatalf("unexpected rule version: %+v", payload)
	}
}

func TestCheckThenReconcileThenQuota(t *testing.T) {
	srv, _ := newTestServer(t)

	checkBody, _ := json.Marshal(CheckRequest{
		Key:  "u1",
		Rule: "spend",
		Cost: 0.5,
	})
	checkReq := httptest.NewRequest(http.MethodPost, "/v1/check", bytes.NewReader(checkBody))
	checkRec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(checkRec, checkReq)

	if checkRec.Code != http.StatusOK {
		t.Fatalf("check status=%d body=%s", checkRec.Code, checkRec.Body.String())
	}

	var checkResp CheckResponse
	if err := json.NewDecoder(checkRec.Body).Decode(&checkResp); err != nil {
		t.Fatal(err)
	}
	if !checkResp.Allowed || checkResp.ReservationID == "" {
		t.Fatalf("unexpected check response: %+v", checkResp)
	}

	reconcileBody, _ := json.Marshal(ReconcileRequest{
		ReservationID: checkResp.ReservationID,
		ActualCost:    0.3,
	})
	reconcileReq := httptest.NewRequest(http.MethodPost, "/v1/reconcile", bytes.NewReader(reconcileBody))
	reconcileRec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(reconcileRec, reconcileReq)
	if reconcileRec.Code != http.StatusOK {
		t.Fatalf("reconcile status=%d body=%s", reconcileRec.Code, reconcileRec.Body.String())
	}

	quotaReq := httptest.NewRequest(http.MethodGet, "/v1/quota/u1", nil)
	quotaRec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(quotaRec, quotaReq)
	if quotaRec.Code != http.StatusOK {
		t.Fatalf("quota status=%d body=%s", quotaRec.Code, quotaRec.Body.String())
	}

	var quotaResp QuotaResponse
	if err := json.NewDecoder(quotaRec.Body).Decode(&quotaResp); err != nil {
		t.Fatal(err)
	}

	found := false
	for _, rule := range quotaResp.Rules {
		if rule.Name == "spend" {
			found = true
			if diff := rule.Remaining - 0.7; diff < -1e-9 || diff > 1e-9 {
				t.Fatalf("want remaining=0.7, got %v", rule.Remaining)
			}
		}
	}
	if !found {
		t.Fatal("spend rule missing from quota response")
	}
}

func TestLoadAndSwap(t *testing.T) {
	srv, _ := newTestServer(t)
	if srv.SwapConfigGuard() == nil {
		t.Fatal("expected config to be present")
	}

	err := LoadAndSwap(context.Background(), "../../../config/rules.yaml", srv)
	if err != nil {
		t.Fatal(err)
	}
	if srv.SwapConfigGuard() == nil {
		t.Fatal("expected config after reload")
	}
}

func TestReconcileRedisFailureReturns500ForFailOpenRule(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := goredis.NewClient(&goredis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	reservations := reservation.New(rdb)
	record, err := reservations.Reserve(context.Background(), "u1", "spend_open", 0.5, time.Minute)
	if err != nil {
		t.Fatal(err)
	}

	brokenRedis := goredis.NewClient(&goredis.Options{Addr: mr.Addr()})
	if err := brokenRedis.Close(); err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{
		Version: "test-version",
		Rules: map[string]config.Rule{
			"spend_open": {
				Algorithm:             config.AlgoTokenBucket,
				Capacity:              1,
				RefillPerSecond:       0,
				ReservationTTLSeconds: 60,
				OnRedisError:          config.FailOpen,
			},
		},
	}
	registry, err := algorithms.BuildRegistry(brokenRedis, cfg)
	if err != nil {
		t.Fatal(err)
	}

	srv := New(rdb, zerolog.Nop(), reservations, observability.NewMetrics(prometheus.NewRegistry()))
	srv.SwapConfig(cfg, registry)

	body, _ := json.Marshal(ReconcileRequest{
		ReservationID: record.ID,
		ActualCost:    0.7,
	})
	req := httptest.NewRequest(http.MethodPost, "/v1/reconcile", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("want 500, got %d body=%s", rec.Code, rec.Body.String())
	}
}
