package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/rs/zerolog"

	"github.com/habibalfauzan1/throttle/internal/gateway/auth"
	"github.com/habibalfauzan1/throttle/internal/gateway/limiter_client"
	"github.com/habibalfauzan1/throttle/internal/gateway/oauth"
	"github.com/habibalfauzan1/throttle/internal/store/postgres"
)

type stubQueryStore struct {
	listUserKeysRows      []postgres.ListUserKeysRow
	listUserKeysErr       error
	getUsageDailyRows     []postgres.GetUsageDailyForUserRow
	getUsageDailyErr      error
	getUsageDailyArg      postgres.GetUsageDailyForUserParams
	getRecentUsageRows    []postgres.GetRecentUsageForUserRow
	getRecentUsageErr     error
	getRecentUsageArg     postgres.GetRecentUsageForUserParams
	listUserQuotaRules    []string
	listUserQuotaRulesErr error
	publicSummary        postgres.GetPublicMetricsSummaryRow
	publicSummaryErr     error
	publicSummaryArg     string
	publicTimelineRows   []postgres.GetPublicRequestsTimelineRow
	publicTimelineErr    error
	publicTimelineArg    string
	publicTopModelRows   []postgres.GetPublicTopModelsRow
	publicTopModelsErr   error
	publicTopModelsArg   postgres.GetPublicTopModelsParams
}

func (s *stubQueryStore) CreateAPIKey(ctx context.Context, arg postgres.CreateAPIKeyParams) (postgres.ApiKey, error) {
	return postgres.ApiKey{}, nil
}

func (s *stubQueryStore) ListUserKeys(ctx context.Context, userID int64) ([]postgres.ListUserKeysRow, error) {
	return s.listUserKeysRows, s.listUserKeysErr
}

func (s *stubQueryStore) RevokeAPIKey(ctx context.Context, arg postgres.RevokeAPIKeyParams) error {
	return nil
}

func (s *stubQueryStore) GetUsageDailyForUser(ctx context.Context, arg postgres.GetUsageDailyForUserParams) ([]postgres.GetUsageDailyForUserRow, error) {
	s.getUsageDailyArg = arg
	return s.getUsageDailyRows, s.getUsageDailyErr
}

func (s *stubQueryStore) GetRecentUsageForUser(ctx context.Context, arg postgres.GetRecentUsageForUserParams) ([]postgres.GetRecentUsageForUserRow, error) {
	s.getRecentUsageArg = arg
	return s.getRecentUsageRows, s.getRecentUsageErr
}

func (s *stubQueryStore) ListUserQuotaRules(ctx context.Context, userID int64) ([]string, error) {
	return s.listUserQuotaRules, s.listUserQuotaRulesErr
}

func (s *stubQueryStore) GetPublicMetricsSummary(ctx context.Context, interval string) (postgres.GetPublicMetricsSummaryRow, error) {
	s.publicSummaryArg = interval
	return s.publicSummary, s.publicSummaryErr
}

func (s *stubQueryStore) GetPublicRequestsTimeline(ctx context.Context, interval string) ([]postgres.GetPublicRequestsTimelineRow, error) {
	s.publicTimelineArg = interval
	return s.publicTimelineRows, s.publicTimelineErr
}

func (s *stubQueryStore) GetPublicTopModels(ctx context.Context, arg postgres.GetPublicTopModelsParams) ([]postgres.GetPublicTopModelsRow, error) {
	s.publicTopModelsArg = arg
	return s.publicTopModelRows, s.publicTopModelsErr
}

func newSessionCookie(t *testing.T, sessions *auth.Sessions, id *auth.Identity) *http.Cookie {
	t.Helper()
	rec := httptest.NewRecorder()
	if err := sessions.Issue(rec, id); err != nil {
		t.Fatal(err)
	}
	cookies := rec.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatal("expected session cookie")
	}
	return cookies[0]
}

func TestUsageDailyReturnsRowsForSelectedRange(t *testing.T) {
	store := &stubQueryStore{
		getUsageDailyRows: []postgres.GetUsageDailyForUserRow{
			{
				Day:          time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC),
				Model:        "groq/llama-3.3-70b",
				InputTokens:  12,
				OutputTokens: 4,
				CostUsd:      0.00123,
			},
		},
	}
	sessions := auth.NewSessions(auth.SessionConfig{
		Secret:   []byte("test-secret-32bytes-long-or-more!"),
		TTL:      time.Hour,
		Insecure: true,
	})
	srv := &Server{
		Queries:  store,
		Sessions: sessions,
		Resolver: stubLookup{},
		GithubOA: &oauth.GithubHandler{},
		Logger:   zerolog.Nop(),
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/usage?range=7d", nil)
	req.AddCookie(newSessionCookie(t, sessions, &auth.Identity{UserID: 9, GithubLogin: "octocat"}))
	srv.Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	if store.getUsageDailyArg.UserID != 9 || store.getUsageDailyArg.Interval != "7 days" {
		t.Fatalf("unexpected query args: %+v", store.getUsageDailyArg)
	}

	var resp struct {
		Rows []struct {
			Day          string  `json:"day"`
			Model        string  `json:"model"`
			InputTokens  int64   `json:"input_tokens"`
			OutputTokens int64   `json:"output_tokens"`
			CostUsd      float64 `json:"cost_usd"`
		} `json:"rows"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Rows) != 1 || resp.Rows[0].Day != "2026-05-01T00:00:00Z" || resp.Rows[0].Model != "groq/llama-3.3-70b" {
		t.Fatalf("unexpected response: %+v", resp)
	}
}

func TestUsageDailyRejectsUnknownRange(t *testing.T) {
	sessions := auth.NewSessions(auth.SessionConfig{
		Secret:   []byte("test-secret-32bytes-long-or-more!"),
		TTL:      time.Hour,
		Insecure: true,
	})
	srv := &Server{
		Queries:  &stubQueryStore{},
		Sessions: sessions,
		Resolver: stubLookup{},
		GithubOA: &oauth.GithubHandler{},
		Logger:   zerolog.Nop(),
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/usage?range=90d", nil)
	req.AddCookie(newSessionCookie(t, sessions, &auth.Identity{UserID: 9, GithubLogin: "octocat"}))
	srv.Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("want 400, got %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestRecentUsageReturnsRows(t *testing.T) {
	store := &stubQueryStore{
		getRecentUsageRows: []postgres.GetRecentUsageForUserRow{
			{
				ID:           11,
				ApiKeyID:     22,
				UserID:       9,
				Model:        "gemini/gemini-2.0-flash",
				InputTokens:  33,
				OutputTokens: 7,
				CostUsd:      0.00456,
				Status:       "ok",
				LatencyMs:    123,
				CreatedAt:    time.Date(2026, 5, 1, 8, 30, 0, 0, time.UTC),
				KeyPrefix:    "ai_live_ab",
				KeyLast4:     "wxyz",
			},
		},
	}
	sessions := auth.NewSessions(auth.SessionConfig{
		Secret:   []byte("test-secret-32bytes-long-or-more!"),
		TTL:      time.Hour,
		Insecure: true,
	})
	srv := &Server{
		Queries:  store,
		Sessions: sessions,
		Resolver: stubLookup{},
		GithubOA: &oauth.GithubHandler{},
		Logger:   zerolog.Nop(),
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/usage/recent?limit=5&offset=10", nil)
	req.AddCookie(newSessionCookie(t, sessions, &auth.Identity{UserID: 9, GithubLogin: "octocat"}))
	srv.Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	if store.getRecentUsageArg.UserID != 9 || store.getRecentUsageArg.Limit != 5 || store.getRecentUsageArg.Offset != 10 {
		t.Fatalf("unexpected query args: %+v", store.getRecentUsageArg)
	}

	var resp struct {
		Rows []struct {
			ID        int64  `json:"id"`
			Status    string `json:"status"`
			CreatedAt string `json:"created_at"`
			KeyPrefix string `json:"key_prefix"`
			KeyLast4  string `json:"key_last4"`
		} `json:"rows"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Rows) != 1 || resp.Rows[0].ID != 11 || resp.Rows[0].Status != "ok" || resp.Rows[0].CreatedAt != "2026-05-01T08:30:00Z" {
		t.Fatalf("unexpected response: %+v", resp)
	}
}

func TestQuotasAggregatesActiveKeys(t *testing.T) {
	store := &stubQueryStore{
		listUserKeysRows: []postgres.ListUserKeysRow{
			{ID: 2, Name: "laptop", KeyPrefix: "ai_live_ab", KeyLast4: "1234"},
			{ID: 3, Name: "server", KeyPrefix: "ai_live_cd", KeyLast4: "5678"},
		},
	}
	limiter := &stubLimiter{
		quotaByKey: map[string]limiter_client.QuotaResponse{
			"api_key:2": {
				Rules: []limiter_client.QuotaRule{
					{Name: "llm_spend_daily", Remaining: 0.08, ResetAtMS: 101},
					{Name: "llm_spend_per_minute", Remaining: 0.03, ResetAtMS: 202},
				},
			},
			"api_key:3": {
				Rules: []limiter_client.QuotaRule{
					{Name: "llm_spend_daily", Remaining: 0.05, ResetAtMS: 303},
				},
			},
		},
	}
	sessions := auth.NewSessions(auth.SessionConfig{
		Secret:   []byte("test-secret-32bytes-long-or-more!"),
		TTL:      time.Hour,
		Insecure: true,
	})
	srv := &Server{
		Queries:  store,
		Sessions: sessions,
		Resolver: stubLookup{},
		GithubOA: &oauth.GithubHandler{},
		Logger:   zerolog.Nop(),
		Limiter:  limiter,
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/quotas", nil)
	req.AddCookie(newSessionCookie(t, sessions, &auth.Identity{UserID: 9, GithubLogin: "octocat"}))
	srv.Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	if len(limiter.quotaKeys) != 2 || limiter.quotaKeys[0] != "api_key:2" || limiter.quotaKeys[1] != "api_key:3" {
		t.Fatalf("unexpected quota keys: %+v", limiter.quotaKeys)
	}

	var resp struct {
		Rules []struct {
			Name      string  `json:"name"`
			Remaining float64 `json:"remaining"`
			ResetAtMS int64   `json:"reset_at_ms"`
		} `json:"rules"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Rules) != 2 {
		t.Fatalf("unexpected response: %+v", resp)
	}
	if resp.Rules[0].Name != "llm_spend_daily" || resp.Rules[0].Remaining != 0.05 || resp.Rules[0].ResetAtMS != 303 {
		t.Fatalf("unexpected first rule: %+v", resp.Rules[0])
	}
}

func TestPublicMetricsReturnsStableEmptyShape(t *testing.T) {
	srv := &Server{
		Queries:  &stubQueryStore{},
		Resolver: stubLookup{},
		GithubOA: &oauth.GithubHandler{},
		Logger:   zerolog.Nop(),
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/public/metrics", nil)
	srv.Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d body=%s", rec.Code, rec.Body.String())
	}

	var resp struct {
		RequestsPerSecond []any `json:"requests_per_sec"`
		AllowCount        int   `json:"allow_count"`
		DenyCount         int   `json:"deny_count"`
		P50MS             int   `json:"p50_ms"`
		P99MS             int   `json:"p99_ms"`
		TopModels         []any `json:"top_models"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if resp.RequestsPerSecond == nil || resp.TopModels == nil {
		t.Fatalf("expected empty slices, got %+v", resp)
	}
}

func TestPublicMetricsReturnsAggregatedData(t *testing.T) {
	store := &stubQueryStore{
		publicSummary: postgres.GetPublicMetricsSummaryRow{
			AllowCount: 17,
			DenyCount:  3,
			P50Ms:      42.5,
			P99Ms:      184.0,
		},
		publicTimelineRows: []postgres.GetPublicRequestsTimelineRow{
			{
				Bucket:       time.Date(2026, 5, 1, 8, 0, 0, 0, time.UTC),
				RequestCount: 120,
			},
			{
				Bucket:       time.Date(2026, 5, 1, 8, 1, 0, 0, time.UTC),
				RequestCount: 30,
			},
		},
		publicTopModelRows: []postgres.GetPublicTopModelsRow{
			{Model: "groq/llama-3.3-70b", RequestCount: 11},
			{Model: "gemini/gemini-2.0-flash", RequestCount: 6},
		},
	}
	srv := &Server{
		Queries:  store,
		Resolver: stubLookup{},
		GithubOA: &oauth.GithubHandler{},
		Logger:   zerolog.Nop(),
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/public/metrics", nil)
	srv.Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	if store.publicSummaryArg != "24 hours" {
		t.Fatalf("unexpected summary interval: %q", store.publicSummaryArg)
	}
	if store.publicTimelineArg != "5 minutes" {
		t.Fatalf("unexpected timeline interval: %q", store.publicTimelineArg)
	}
	if store.publicTopModelsArg.Interval != "24 hours" || store.publicTopModelsArg.Limit != 5 {
		t.Fatalf("unexpected top models params: %+v", store.publicTopModelsArg)
	}

	var resp publicMetricsResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if resp.AllowCount != 17 || resp.DenyCount != 3 || resp.P50MS != 42 || resp.P99MS != 184 {
		t.Fatalf("unexpected summary: %+v", resp)
	}
	if len(resp.RequestsPerSecond) != 2 {
		t.Fatalf("unexpected timeline length: %+v", resp.RequestsPerSecond)
	}
	if resp.RequestsPerSecond[0].TS != time.Date(2026, 5, 1, 8, 0, 0, 0, time.UTC).UnixMilli() {
		t.Fatalf("unexpected first timeline point: %+v", resp.RequestsPerSecond[0])
	}
	if resp.RequestsPerSecond[0].Value != 2 || resp.RequestsPerSecond[1].Value != 0.5 {
		t.Fatalf("unexpected timeline values: %+v", resp.RequestsPerSecond)
	}
	if len(resp.TopModels) != 2 || resp.TopModels[0].Model != "groq/llama-3.3-70b" || resp.TopModels[0].Count != 11 {
		t.Fatalf("unexpected top models: %+v", resp.TopModels)
	}
}
