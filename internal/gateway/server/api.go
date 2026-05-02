package server

import (
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/habibalfauzan1/throttle/internal/gateway/auth"
	"github.com/habibalfauzan1/throttle/internal/gateway/limiter_client"
	"github.com/habibalfauzan1/throttle/internal/store/postgres"
)

type usageDailyRow struct {
	Day          string  `json:"day"`
	Model        string  `json:"model"`
	InputTokens  int64   `json:"input_tokens"`
	OutputTokens int64   `json:"output_tokens"`
	CostUsd      float64 `json:"cost_usd"`
}

type recentUsageRow struct {
	ID           int64   `json:"id"`
	Model        string  `json:"model"`
	InputTokens  int32   `json:"input_tokens"`
	OutputTokens int32   `json:"output_tokens"`
	CostUsd      float64 `json:"cost_usd"`
	Status       string  `json:"status"`
	LatencyMs    int32   `json:"latency_ms"`
	CreatedAt    string  `json:"created_at"`
	KeyPrefix    string  `json:"key_prefix"`
	KeyLast4     string  `json:"key_last4"`
}

type quotaRuleResponse struct {
	Name      string  `json:"name"`
	Remaining float64 `json:"remaining"`
	ResetAtMS int64   `json:"reset_at_ms"`
}

type quotaKeyResponse struct {
	KeyID  int64               `json:"key_id"`
	Name   string              `json:"name"`
	Prefix string              `json:"prefix"`
	Last4  string              `json:"last4"`
	Rules  []quotaRuleResponse `json:"rules"`
}

type quotasResponse struct {
	Rules []quotaRuleResponse `json:"rules"`
	Keys  []quotaKeyResponse  `json:"keys,omitempty"`
}

type publicMetricsResponse struct {
	RequestsPerSecond []publicMetricPoint  `json:"requests_per_sec"`
	AllowCount        int                  `json:"allow_count"`
	DenyCount         int                  `json:"deny_count"`
	P50MS             int                  `json:"p50_ms"`
	P99MS             int                  `json:"p99_ms"`
	TopModels         []publicModelCounter `json:"top_models"`
}

type publicMetricPoint struct {
	TS    int64   `json:"ts"`
	Value float64 `json:"value"`
}

type publicModelCounter struct {
	Model string `json:"model"`
	Count int    `json:"count"`
}

func (s *Server) handleUsage(w http.ResponseWriter, r *http.Request) {
	id, _ := auth.IdentityFrom(r.Context())
	queries := s.queryStore()
	if queries == nil {
		http.Error(w, "db unavailable", http.StatusServiceUnavailable)
		return
	}

	interval, ok := usageIntervalForRange(r.URL.Query().Get("range"))
	if !ok {
		writeJSONError(w, http.StatusBadRequest, "range must be one of 24h, 7d, 30d")
		return
	}

	rows, err := queries.GetUsageDailyForUser(r.Context(), postgres.GetUsageDailyForUserParams{
		UserID:   id.UserID,
		Interval: interval,
	})
	if err != nil {
		http.Error(w, "usage", http.StatusInternalServerError)
		return
	}

	resp := make([]usageDailyRow, 0, len(rows))
	for _, row := range rows {
		resp = append(resp, usageDailyRow{
			Day:          row.Day.UTC().Format(time.RFC3339),
			Model:        row.Model,
			InputTokens:  row.InputTokens,
			OutputTokens: row.OutputTokens,
			CostUsd:      row.CostUsd,
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{"rows": resp})
}

func (s *Server) handleRecentUsage(w http.ResponseWriter, r *http.Request) {
	id, _ := auth.IdentityFrom(r.Context())
	queries := s.queryStore()
	if queries == nil {
		http.Error(w, "db unavailable", http.StatusServiceUnavailable)
		return
	}

	limit, err := parsePositiveInt(r.URL.Query().Get("limit"), 50)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "limit must be a positive integer")
		return
	}
	offset, err := parseNonNegativeInt(r.URL.Query().Get("offset"), 0)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "offset must be a non-negative integer")
		return
	}

	rows, err := queries.GetRecentUsageForUser(r.Context(), postgres.GetRecentUsageForUserParams{
		UserID: id.UserID,
		Limit:  int32(limit),
		Offset: int32(offset),
	})
	if err != nil {
		http.Error(w, "recent usage", http.StatusInternalServerError)
		return
	}

	resp := make([]recentUsageRow, 0, len(rows))
	for _, row := range rows {
		resp = append(resp, recentUsageRow{
			ID:           row.ID,
			Model:        row.Model,
			InputTokens:  row.InputTokens,
			OutputTokens: row.OutputTokens,
			CostUsd:      row.CostUsd,
			Status:       row.Status,
			LatencyMs:    row.LatencyMs,
			CreatedAt:    row.CreatedAt.UTC().Format(time.RFC3339),
			KeyPrefix:    row.KeyPrefix,
			KeyLast4:     row.KeyLast4,
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{"rows": resp})
}

func (s *Server) handleQuotas(w http.ResponseWriter, r *http.Request) {
	queries := s.queryStore()
	if queries == nil || s.Limiter == nil {
		http.Error(w, "quota endpoint unavailable", http.StatusServiceUnavailable)
		return
	}
	id, _ := auth.IdentityFrom(r.Context())

	assignedRules, err := queries.ListUserQuotaRules(r.Context(), id.UserID)
	if err != nil {
		http.Error(w, "quota rules", http.StatusInternalServerError)
		return
	}
	allowedRules := make(map[string]struct{}, len(assignedRules))
	for _, rule := range assignedRules {
		allowedRules[rule] = struct{}{}
	}

	keys, err := queries.ListUserKeys(r.Context(), id.UserID)
	if err != nil {
		http.Error(w, "keys", http.StatusInternalServerError)
		return
	}

	aggregated := make(map[string]quotaRuleResponse)
	keyResponses := make([]quotaKeyResponse, 0, len(keys))
	for _, key := range keys {
		if key.RevokedAt != nil {
			continue
		}

		quota, err := s.Limiter.Quota(r.Context(), limiterKeyForKeyID(key.ID))
		if err != nil {
			http.Error(w, "quota lookup", http.StatusBadGateway)
			return
		}

		keyRuleRows := make([]quotaRuleResponse, 0, len(quota.Rules))
		for _, rule := range quota.Rules {
			if len(allowedRules) > 0 {
				if _, ok := allowedRules[rule.Name]; !ok {
					continue
				}
			}

			row := quotaRuleResponse{
				Name:      rule.Name,
				Remaining: rule.Remaining,
				ResetAtMS: rule.ResetAtMS,
			}
			keyRuleRows = append(keyRuleRows, row)

			current, ok := aggregated[rule.Name]
			if !ok || row.Remaining < current.Remaining || (row.Remaining == current.Remaining && row.ResetAtMS > current.ResetAtMS) {
				aggregated[rule.Name] = row
			}
		}

		sort.Slice(keyRuleRows, func(i, j int) bool { return keyRuleRows[i].Name < keyRuleRows[j].Name })
		keyResponses = append(keyResponses, quotaKeyResponse{
			KeyID:  key.ID,
			Name:   key.Name,
			Prefix: key.KeyPrefix,
			Last4:  key.KeyLast4,
			Rules:  keyRuleRows,
		})
	}

	rules := make([]quotaRuleResponse, 0, len(aggregated))
	for _, rule := range aggregated {
		rules = append(rules, rule)
	}
	sort.Slice(rules, func(i, j int) bool { return rules[i].Name < rules[j].Name })
	sort.Slice(keyResponses, func(i, j int) bool { return keyResponses[i].KeyID < keyResponses[j].KeyID })

	writeJSON(w, http.StatusOK, quotasResponse{
		Rules: rules,
		Keys:  keyResponses,
	})
}

func (s *Server) handlePublicMetrics(w http.ResponseWriter, r *http.Request) {
	queries := s.queryStore()
	if queries == nil {
		http.Error(w, "db unavailable", http.StatusServiceUnavailable)
		return
	}

	summary, err := queries.GetPublicMetricsSummary(r.Context(), "24 hours")
	if err != nil {
		http.Error(w, "public metrics summary", http.StatusInternalServerError)
		return
	}
	timelineRows, err := queries.GetPublicRequestsTimeline(r.Context(), "5 minutes")
	if err != nil {
		http.Error(w, "public metrics timeline", http.StatusInternalServerError)
		return
	}
	topModelsRows, err := queries.GetPublicTopModels(r.Context(), postgres.GetPublicTopModelsParams{
		Interval: "24 hours",
		Limit:    5,
	})
	if err != nil {
		http.Error(w, "public metrics top models", http.StatusInternalServerError)
		return
	}

	points := make([]publicMetricPoint, 0, len(timelineRows))
	for _, row := range timelineRows {
		points = append(points, publicMetricPoint{
			TS:    row.Bucket.UTC().UnixMilli(),
			Value: float64(row.RequestCount) / 60.0,
		})
	}

	topModels := make([]publicModelCounter, 0, len(topModelsRows))
	for _, row := range topModelsRows {
		topModels = append(topModels, publicModelCounter{
			Model: row.Model,
			Count: int(row.RequestCount),
		})
	}

	writeJSON(w, http.StatusOK, publicMetricsResponse{
		RequestsPerSecond: points,
		AllowCount:        int(summary.AllowCount),
		DenyCount:         int(summary.DenyCount),
		P50MS:             int(summary.P50Ms),
		P99MS:             int(summary.P99Ms),
		TopModels:         topModels,
	})
}

func usageIntervalForRange(v string) (string, bool) {
	switch v {
	case "24h":
		return "24 hours", true
	case "7d":
		return "7 days", true
	case "30d":
		return "30 days", true
	default:
		return "", false
	}
}

func parsePositiveInt(raw string, fallback int) (int, error) {
	if raw == "" {
		return fallback, nil
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v <= 0 {
		return 0, errInvalidInteger
	}
	return v, nil
}

func parseNonNegativeInt(raw string, fallback int) (int, error) {
	if raw == "" {
		return fallback, nil
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v < 0 {
		return 0, errInvalidInteger
	}
	return v, nil
}

var errInvalidInteger = strconv.ErrSyntax

func limiterRulesToResponse(rules []limiter_client.QuotaRule) []quotaRuleResponse {
	out := make([]quotaRuleResponse, 0, len(rules))
	for _, rule := range rules {
		out = append(out, quotaRuleResponse{
			Name:      rule.Name,
			Remaining: rule.Remaining,
			ResetAtMS: rule.ResetAtMS,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
