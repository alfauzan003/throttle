package limiter_client

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestClientCheck_RetriesServerErrorAndParsesDecision(t *testing.T) {
	t.Parallel()

	attempts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		if r.URL.Path != "/v1/check" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		if attempts == 1 {
			http.Error(w, "temporary", http.StatusBadGateway)
			return
		}

		var req CheckRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		if req.Key != "user-1" || req.Rule != "llm_spend_daily" || req.Cost != 0.12 {
			t.Fatalf("unexpected request: %+v", req)
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(CheckResponse{
			Allowed:       true,
			Remaining:     0.88,
			ResetAtMS:     1710000000000,
			ReservationID: "res_123",
		})
	}))
	defer server.Close()

	client := New(Config{
		BaseURL:    server.URL,
		Timeout:    time.Second,
		MaxRetries: 1,
	})

	resp, err := client.Check(context.Background(), CheckRequest{
		Key:  "user-1",
		Rule: "llm_spend_daily",
		Cost: 0.12,
	})
	if err != nil {
		t.Fatal(err)
	}
	if attempts != 2 {
		t.Fatalf("want 2 attempts, got %d", attempts)
	}
	if !resp.Allowed || resp.ReservationID != "res_123" || resp.Remaining != 0.88 {
		t.Fatalf("unexpected response: %+v", resp)
	}
}

func TestClientCheck_ReturnsUnavailableOnConnectionError(t *testing.T) {
	t.Parallel()

	client := New(Config{
		BaseURL:    "http://127.0.0.1:1",
		Timeout:    100 * time.Millisecond,
		MaxRetries: 0,
	})

	_, err := client.Check(context.Background(), CheckRequest{
		Key:  "user-1",
		Rule: "llm_spend_daily",
		Cost: 0.12,
	})
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("want ErrUnavailable, got %v", err)
	}
}

func TestClientReconcile_PostsPayload(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/reconcile" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}

		var req ReconcileRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		if req.ReservationID != "res_123" || req.ActualCost != 0.09 {
			t.Fatalf("unexpected request: %+v", req)
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
	}))
	defer server.Close()

	client := New(Config{BaseURL: server.URL, Timeout: time.Second})
	if err := client.Reconcile(context.Background(), "res_123", 0.09); err != nil {
		t.Fatal(err)
	}
}

func TestClientQuota_ParsesRules(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/quota/user-1" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(QuotaResponse{
			Rules: []QuotaRule{
				{Name: "llm_spend_daily", Remaining: 0.45, ResetAtMS: 1710000000000},
			},
		})
	}))
	defer server.Close()

	client := New(Config{BaseURL: server.URL, Timeout: time.Second})
	resp, err := client.Quota(context.Background(), "user-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Rules) != 1 || resp.Rules[0].Name != "llm_spend_daily" {
		t.Fatalf("unexpected quota response: %+v", resp)
	}
}

func TestClientHealth_ParsesStatus(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(HealthResponse{
			OK:          true,
			RuleVersion: "v1",
		})
	}))
	defer server.Close()

	client := New(Config{BaseURL: server.URL, Timeout: time.Second})
	resp, err := client.Health(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !resp.OK || resp.RuleVersion != "v1" {
		t.Fatalf("unexpected health response: %+v", resp)
	}
}
