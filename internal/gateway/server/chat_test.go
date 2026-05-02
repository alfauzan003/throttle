package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rs/zerolog"

	"github.com/habibalfauzan1/throttle/internal/gateway/auth"
	"github.com/habibalfauzan1/throttle/internal/gateway/limiter_client"
	"github.com/habibalfauzan1/throttle/internal/gateway/oauth"
	"github.com/habibalfauzan1/throttle/internal/gateway/providers"
	"github.com/habibalfauzan1/throttle/internal/store/postgres"
)

type stubModelResolver struct {
	resolved providers.ResolvedModel
	err      error
}

func (s stubModelResolver) Resolve(model string) (providers.ResolvedModel, error) {
	return s.resolved, s.err
}

func (s stubModelResolver) Models() []string {
	if s.resolved.CanonicalModel == "" {
		return nil
	}
	return []string{s.resolved.CanonicalModel}
}

type stubProvider struct {
	resp         providers.ChatResponse
	err          error
	streamEvents []providers.StreamEvent
	streamErr    error
}

func (s stubProvider) Name() string { return "stub" }
func (s stubProvider) Chat(context.Context, providers.ChatRequest) (providers.ChatResponse, error) {
	return s.resp, s.err
}
func (s stubProvider) ChatStream(context.Context, providers.ChatRequest) (<-chan providers.StreamEvent, error) {
	if s.streamErr != nil {
		return nil, s.streamErr
	}
	ch := make(chan providers.StreamEvent)
	go func() {
		defer close(ch)
		for _, event := range s.streamEvents {
			ch <- event
		}
	}()
	return ch, nil
}

type stubLimiter struct {
	checkReq        limiter_client.CheckRequest
	checkResp       limiter_client.CheckResponse
	checkErr        error
	quotaResp       limiter_client.QuotaResponse
	quotaByKey      map[string]limiter_client.QuotaResponse
	quotaErr        error
	quotaKeys       []string
	reconcileID     string
	reconcileCost   float64
	reconcileErr    error
	checkCalled     bool
	quotaCalled     bool
	reconcileCalled bool
}

func (s *stubLimiter) Check(ctx context.Context, req limiter_client.CheckRequest) (limiter_client.CheckResponse, error) {
	s.checkCalled = true
	s.checkReq = req
	return s.checkResp, s.checkErr
}

func (s *stubLimiter) Reconcile(ctx context.Context, reservationID string, actualCost float64) error {
	s.reconcileCalled = true
	s.reconcileID = reservationID
	s.reconcileCost = actualCost
	return s.reconcileErr
}

func (s *stubLimiter) Quota(ctx context.Context, key string) (limiter_client.QuotaResponse, error) {
	s.quotaCalled = true
	s.quotaKeys = append(s.quotaKeys, key)
	if s.quotaErr != nil {
		return limiter_client.QuotaResponse{}, s.quotaErr
	}
	if s.quotaByKey != nil {
		if resp, ok := s.quotaByKey[key]; ok {
			return resp, nil
		}
	}
	return s.quotaResp, nil
}

type stubUsageLogger struct {
	rows []postgres.InsertUsageLogParams
}

func (s *stubUsageLogger) WriteAsync(row postgres.InsertUsageLogParams) bool {
	s.rows = append(s.rows, row)
	return true
}

type stubReconcileQueue struct {
	reservationID string
	actualCost    float64
	called        bool
}

func (s *stubReconcileQueue) Enqueue(reservationID string, actualCost float64) error {
	s.called = true
	s.reservationID = reservationID
	s.actualCost = actualCost
	return nil
}

func TestChatCompletions_NonStreamingSuccess(t *testing.T) {
	limiter := &stubLimiter{
		checkResp: limiter_client.CheckResponse{
			Allowed:       true,
			ReservationID: "res_123",
		},
	}
	usage := &stubUsageLogger{}

	srv := &Server{
		Resolver: stubLookup{id: &auth.Identity{UserID: 1, KeyID: 2, GithubLogin: "octocat"}},
		GithubOA: &oauth.GithubHandler{},
		Logger:   zerolog.Nop(),
		Registry: stubModelResolver{
			resolved: providers.ResolvedModel{
				Provider:      stubProvider{resp: providers.ChatResponse{ID: "chat_1", Model: "llama-3.3-70b-versatile", Choices: []providers.ChatChoice{{Index: 0, Message: providers.Message{Role: "assistant", Content: "Hello there"}, FinishReason: "stop"}}, Usage: providers.Usage{InputTokens: 20, OutputTokens: 6, TotalTokens: 26}}},
				UpstreamModel: "llama-3.3-70b-versatile",
				Pricing:       providers.ModelPricing{InputPerMillion: 0.59, OutputPerMillion: 0.79},
			},
		},
		Limiter: limiter,
		Usage:   usage,
	}

	body := bytes.NewBufferString(`{"model":"groq/llama-3.3-70b","messages":[{"role":"user","content":"Say hello"}],"max_tokens":32}`)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", body)
	req.Header.Set("Authorization", "Bearer ai_live_xxxxxxxxxxxxxxxxxxxxxxxxxx")
	req.Header.Set("Content-Type", "application/json")

	srv.Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	if !limiter.checkCalled {
		t.Fatal("expected limiter check to be called")
	}
	if limiter.checkReq.Key != "api_key:2" || limiter.checkReq.Rule != "llm_spend_daily" {
		t.Fatalf("unexpected limiter check request: %+v", limiter.checkReq)
	}
	if !limiter.reconcileCalled || limiter.reconcileID != "res_123" {
		t.Fatalf("unexpected reconcile call: %+v", limiter)
	}
	if len(usage.rows) != 1 || usage.rows[0].Status != "ok" || usage.rows[0].Model != "groq/llama-3.3-70b" {
		t.Fatalf("unexpected usage rows: %+v", usage.rows)
	}

	var resp struct {
		Model string `json:"model"`
		Usage struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
			TotalTokens      int `json:"total_tokens"`
		} `json:"usage"`
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if resp.Choices[0].Message.Content != "Hello there" {
		t.Fatalf("unexpected response body: %+v", resp)
	}
	if resp.Usage.PromptTokens != 20 || resp.Usage.CompletionTokens != 6 || resp.Usage.TotalTokens != 26 {
		t.Fatalf("unexpected usage body: %+v", resp.Usage)
	}
}

func TestChatCompletions_DeniedWritesUsageAndReturns429(t *testing.T) {
	limiter := &stubLimiter{
		checkResp: limiter_client.CheckResponse{
			Allowed:      false,
			RetryAfterMS: 2500,
		},
	}
	usage := &stubUsageLogger{}

	srv := &Server{
		Resolver: stubLookup{id: &auth.Identity{UserID: 1, KeyID: 2, GithubLogin: "octocat"}},
		GithubOA: &oauth.GithubHandler{},
		Logger:   zerolog.Nop(),
		Registry: stubModelResolver{
			resolved: providers.ResolvedModel{
				Provider:      stubProvider{},
				UpstreamModel: "llama-3.3-70b-versatile",
				Pricing:       providers.ModelPricing{InputPerMillion: 0.59, OutputPerMillion: 0.79},
			},
		},
		Limiter: limiter,
		Usage:   usage,
	}

	body := bytes.NewBufferString(`{"model":"groq/llama-3.3-70b","messages":[{"role":"user","content":"Say hello"}],"max_tokens":32}`)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", body)
	req.Header.Set("Authorization", "Bearer ai_live_xxxxxxxxxxxxxxxxxxxxxxxxxx")
	req.Header.Set("Content-Type", "application/json")

	srv.Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("want 429, got %d body=%s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Retry-After"); got != "3" {
		t.Fatalf("unexpected Retry-After header: %q", got)
	}
	if len(usage.rows) != 1 || usage.rows[0].Status != "denied" {
		t.Fatalf("unexpected usage rows: %+v", usage.rows)
	}
}

func TestChatCompletions_ReconcileFailureEnqueuesRetry(t *testing.T) {
	queue := &stubReconcileQueue{}
	limiter := &stubLimiter{
		checkResp:    limiter_client.CheckResponse{Allowed: true, ReservationID: "res_123"},
		reconcileErr: errors.New("temporary failure"),
	}

	srv := &Server{
		Resolver: stubLookup{id: &auth.Identity{UserID: 1, KeyID: 2, GithubLogin: "octocat"}},
		GithubOA: &oauth.GithubHandler{},
		Logger:   zerolog.Nop(),
		Registry: stubModelResolver{
			resolved: providers.ResolvedModel{
				Provider:      stubProvider{resp: providers.ChatResponse{ID: "chat_1", Model: "llama-3.3-70b-versatile", Choices: []providers.ChatChoice{{Index: 0, Message: providers.Message{Role: "assistant", Content: "Hello there"}, FinishReason: "stop"}}, Usage: providers.Usage{InputTokens: 20, OutputTokens: 6, TotalTokens: 26}}},
				UpstreamModel: "llama-3.3-70b-versatile",
				Pricing:       providers.ModelPricing{InputPerMillion: 0.59, OutputPerMillion: 0.79},
			},
		},
		Limiter:    limiter,
		Usage:      &stubUsageLogger{},
		ReconcileQ: queue,
	}

	body := bytes.NewBufferString(`{"model":"groq/llama-3.3-70b","messages":[{"role":"user","content":"Say hello"}],"max_tokens":32}`)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", body)
	req.Header.Set("Authorization", "Bearer ai_live_xxxxxxxxxxxxxxxxxxxxxxxxxx")
	req.Header.Set("Content-Type", "application/json")

	srv.Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	if !queue.called || queue.reservationID != "res_123" {
		t.Fatalf("expected queue enqueue, got %+v", queue)
	}
}

func TestChatCompletions_StreamingSuccess(t *testing.T) {
	limiter := &stubLimiter{
		checkResp: limiter_client.CheckResponse{
			Allowed:       true,
			ReservationID: "res_stream",
		},
	}
	usage := &stubUsageLogger{}

	srv := &Server{
		Resolver: stubLookup{id: &auth.Identity{UserID: 1, KeyID: 2, GithubLogin: "octocat"}},
		GithubOA: &oauth.GithubHandler{},
		Logger:   zerolog.Nop(),
		Registry: stubModelResolver{
			resolved: providers.ResolvedModel{
				Provider: stubProvider{streamEvents: []providers.StreamEvent{
					{Delta: "Hello"},
					{Delta: " there"},
					{FinishReason: "stop", Usage: &providers.Usage{InputTokens: 21, OutputTokens: 4, TotalTokens: 25}},
					{Done: true},
				}},
				UpstreamModel: "llama-3.3-70b-versatile",
				Pricing:       providers.ModelPricing{InputPerMillion: 0.59, OutputPerMillion: 0.79},
			},
		},
		Limiter: limiter,
		Usage:   usage,
	}

	body := bytes.NewBufferString(`{"model":"groq/llama-3.3-70b","messages":[{"role":"user","content":"Say hello"}],"max_tokens":32,"stream":true}`)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", body)
	req.Header.Set("Authorization", "Bearer ai_live_xxxxxxxxxxxxxxxxxxxxxxxxxx")
	req.Header.Set("Content-Type", "application/json")

	srv.Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); got != "text/event-stream" {
		t.Fatalf("unexpected content type: %q", got)
	}
	bodyText := rec.Body.String()
	if !strings.Contains(bodyText, `data: {"id":"chatcmpl-stream"`) {
		t.Fatalf("unexpected SSE body: %s", bodyText)
	}
	if !strings.Contains(bodyText, `"content":"Hello"`) || !strings.Contains(bodyText, `"content":" there"`) {
		t.Fatalf("expected streamed content chunks, got %s", bodyText)
	}
	if !strings.Contains(bodyText, `"finish_reason":"stop"`) || !strings.Contains(bodyText, "data: [DONE]") {
		t.Fatalf("expected final stream markers, got %s", bodyText)
	}
	if !limiter.reconcileCalled || limiter.reconcileID != "res_stream" {
		t.Fatalf("unexpected reconcile call: %+v", limiter)
	}
	if len(usage.rows) != 1 || usage.rows[0].Status != "ok" || usage.rows[0].OutputTokens != 4 {
		t.Fatalf("unexpected usage rows: %+v", usage.rows)
	}
}

func TestChatCompletions_StreamingTruncationMarksUsageError(t *testing.T) {
	limiter := &stubLimiter{
		checkResp: limiter_client.CheckResponse{
			Allowed:       true,
			ReservationID: "res_stream",
		},
	}
	usage := &stubUsageLogger{}

	srv := &Server{
		Resolver: stubLookup{id: &auth.Identity{UserID: 1, KeyID: 2, GithubLogin: "octocat"}},
		GithubOA: &oauth.GithubHandler{},
		Logger:   zerolog.Nop(),
		Registry: stubModelResolver{
			resolved: providers.ResolvedModel{
				Provider: stubProvider{streamEvents: []providers.StreamEvent{
					{Delta: "partial"},
				}},
				UpstreamModel: "llama-3.3-70b-versatile",
				Pricing:       providers.ModelPricing{InputPerMillion: 0.59, OutputPerMillion: 0.79},
			},
		},
		Limiter: limiter,
		Usage:   usage,
	}

	body := bytes.NewBufferString(`{"model":"groq/llama-3.3-70b","messages":[{"role":"user","content":"Say hello"}],"max_tokens":32,"stream":true}`)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", body)
	req.Header.Set("Authorization", "Bearer ai_live_xxxxxxxxxxxxxxxxxxxxxxxxxx")
	req.Header.Set("Content-Type", "application/json")

	srv.Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	if !limiter.reconcileCalled || limiter.reconcileID != "res_stream" || limiter.reconcileCost != 0 {
		t.Fatalf("unexpected reconcile call: %+v", limiter)
	}
	if len(usage.rows) != 1 || usage.rows[0].Status != "upstream_error" {
		t.Fatalf("unexpected usage rows: %+v", usage.rows)
	}
	if strings.Contains(rec.Body.String(), "data: [DONE]") {
		t.Fatalf("did not expect done marker for truncated stream: %s", rec.Body.String())
	}
}
