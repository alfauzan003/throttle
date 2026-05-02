package server

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/habibalfauzan1/throttle/internal/gateway/auth"
	"github.com/habibalfauzan1/throttle/internal/gateway/estimate"
	"github.com/habibalfauzan1/throttle/internal/gateway/limiter_client"
	"github.com/habibalfauzan1/throttle/internal/gateway/providers"
	gwstream "github.com/habibalfauzan1/throttle/internal/gateway/stream"
	"github.com/habibalfauzan1/throttle/internal/store/postgres"
)

type openAIChatRequest struct {
	Model       string              `json:"model"`
	Messages    []providers.Message `json:"messages"`
	MaxTokens   int                 `json:"max_tokens,omitempty"`
	Temperature float64             `json:"temperature,omitempty"`
	Stream      bool                `json:"stream,omitempty"`
}

type openAIChatResponse struct {
	ID      string             `json:"id,omitempty"`
	Object  string             `json:"object,omitempty"`
	Model   string             `json:"model"`
	Choices []openAIChatChoice `json:"choices"`
	Usage   openAIUsage        `json:"usage"`
}

type openAIChatChoice struct {
	Index        int               `json:"index"`
	Message      providers.Message `json:"message"`
	FinishReason string            `json:"finish_reason,omitempty"`
}

type openAIUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

func (s *Server) handleChatCompletions(w http.ResponseWriter, r *http.Request) {
	id, ok := auth.IdentityFrom(r.Context())
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "missing api identity")
		return
	}
	if s.Registry == nil || s.Limiter == nil || s.Usage == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "chat completions unavailable")
		return
	}

	var req openAIChatRequest
	if err := decodeJSON(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.Model == "" || len(req.Messages) == 0 {
		writeJSONError(w, http.StatusBadRequest, "model and messages are required")
		return
	}

	resolved, err := s.Registry.Resolve(req.Model)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "unknown model")
		return
	}

	estimateResult, err := estimate.CountMessages(req.Model, req.Messages)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "token estimate failed")
		return
	}
	estimatedCost := costForUsage(resolved.Pricing, estimateResult, maxInt(req.MaxTokens, 0))

	start := time.Now()
	decision, err := s.Limiter.Check(r.Context(), limiter_client.CheckRequest{
		Key:  limiterKey(id),
		Rule: "llm_spend_daily",
		Cost: estimatedCost,
	})
	if err != nil {
		writeJSONError(w, http.StatusServiceUnavailable, "rate limiter unavailable")
		return
	}
	if !decision.Allowed {
		s.Usage.WriteAsync(postgres.InsertUsageLogParams{
			ApiKeyID:     id.KeyID,
			UserID:       id.UserID,
			Model:        req.Model,
			InputTokens:  int32(estimateResult),
			OutputTokens: 0,
			CostUsd:      estimatedCost,
			Status:       "denied",
			LatencyMs:    int32(time.Since(start).Milliseconds()),
		})
		if decision.RetryAfterMS > 0 {
			w.Header().Set("Retry-After", strconv.FormatInt((decision.RetryAfterMS+999)/1000, 10))
		}
		writeJSONError(w, http.StatusTooManyRequests, "quota exceeded")
		return
	}

	if req.Stream {
		events, err := resolved.Provider.ChatStream(r.Context(), providers.ChatRequest{
			Model:       resolved.UpstreamModel,
			Messages:    req.Messages,
			MaxTokens:   req.MaxTokens,
			Temperature: req.Temperature,
			Stream:      true,
		})
		if err != nil {
			s.reconcileAsync(decision.ReservationID, 0)
			writeJSONError(w, http.StatusBadGateway, "upstream provider failed")
			return
		}

		finalUsage, err := gwstream.ForwardChatCompletions(w, req.Model, events)
		actualCost := costForUsage(resolved.Pricing, finalUsage.InputTokens, finalUsage.OutputTokens)
		s.reconcileAsync(decision.ReservationID, actualCost)
		status := "ok"
		if err != nil {
			status = "upstream_error"
		}
		s.Usage.WriteAsync(postgres.InsertUsageLogParams{
			ApiKeyID:     id.KeyID,
			UserID:       id.UserID,
			Model:        req.Model,
			InputTokens:  int32(finalUsage.InputTokens),
			OutputTokens: int32(finalUsage.OutputTokens),
			CostUsd:      actualCost,
			Status:       status,
			LatencyMs:    int32(time.Since(start).Milliseconds()),
		})
		if err != nil {
			s.Logger.Error().Err(err).Msg("stream forwarding failed")
		}
		return
	}

	upstreamResp, err := resolved.Provider.Chat(r.Context(), providers.ChatRequest{
		Model:       resolved.UpstreamModel,
		Messages:    req.Messages,
		MaxTokens:   req.MaxTokens,
		Temperature: req.Temperature,
		Stream:      false,
	})
	if err != nil {
		s.reconcileAsync(decision.ReservationID, 0)
		writeJSONError(w, http.StatusBadGateway, "upstream provider failed")
		return
	}

	actualCost := costForUsage(resolved.Pricing, upstreamResp.Usage.InputTokens, upstreamResp.Usage.OutputTokens)
	s.reconcileAsync(decision.ReservationID, actualCost)
	s.Usage.WriteAsync(postgres.InsertUsageLogParams{
		ApiKeyID:     id.KeyID,
		UserID:       id.UserID,
		Model:        req.Model,
		InputTokens:  int32(upstreamResp.Usage.InputTokens),
		OutputTokens: int32(upstreamResp.Usage.OutputTokens),
		CostUsd:      actualCost,
		Status:       "ok",
		LatencyMs:    int32(time.Since(start).Milliseconds()),
	})

	writeJSON(w, http.StatusOK, toOpenAIChatResponse(upstreamResp))
}

func (s *Server) reconcileAsync(reservationID string, actualCost float64) {
	if reservationID == "" {
		return
	}
	if err := s.Limiter.Reconcile(context.Background(), reservationID, actualCost); err != nil && s.ReconcileQ != nil {
		_ = s.ReconcileQ.Enqueue(reservationID, actualCost)
	}
}

func toOpenAIChatResponse(resp providers.ChatResponse) openAIChatResponse {
	choices := make([]openAIChatChoice, 0, len(resp.Choices))
	for _, choice := range resp.Choices {
		choices = append(choices, openAIChatChoice{
			Index:        choice.Index,
			Message:      choice.Message,
			FinishReason: choice.FinishReason,
		})
	}
	return openAIChatResponse{
		ID:      resp.ID,
		Object:  "chat.completion",
		Model:   resp.Model,
		Choices: choices,
		Usage: openAIUsage{
			PromptTokens:     resp.Usage.InputTokens,
			CompletionTokens: resp.Usage.OutputTokens,
			TotalTokens:      resp.Usage.TotalTokens,
		},
	}
}

func costForUsage(pricing providers.ModelPricing, inputTokens int, outputTokens int) float64 {
	return (float64(inputTokens)*pricing.InputPerMillion + float64(outputTokens)*pricing.OutputPerMillion) / 1_000_000
}

func limiterKey(id *auth.Identity) string {
	return limiterKeyForKeyID(id.KeyID)
}

func limiterKeyForKeyID(keyID int64) string {
	return fmt.Sprintf("api_key:%d", keyID)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
