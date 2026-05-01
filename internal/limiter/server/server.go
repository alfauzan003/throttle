package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync/atomic"
	"time"

	goredis "github.com/redis/go-redis/v9"
	"github.com/rs/zerolog"

	"github.com/habibalfauzan1/throttle/internal/limiter/algorithms"
	"github.com/habibalfauzan1/throttle/internal/limiter/config"
	"github.com/habibalfauzan1/throttle/internal/limiter/observability"
	"github.com/habibalfauzan1/throttle/internal/limiter/reservation"
)

type Server struct {
	rdb          goredis.Scripter
	logger       zerolog.Logger
	reservations *reservation.Store
	metrics      *observability.Metrics
	rules        atomic.Pointer[config.Config]
	registry     atomic.Pointer[algorithms.Registry]
}

func New(rdb goredis.Scripter, logger zerolog.Logger, reservations *reservation.Store, metrics *observability.Metrics) *Server {
	return &Server{
		rdb:          rdb,
		logger:       logger,
		reservations: reservations,
		metrics:      metrics,
	}
}

func (s *Server) SwapConfig(cfg *config.Config, registry *algorithms.Registry) {
	s.rules.Store(cfg)
	s.registry.Store(registry)
}

func (s *Server) SwapConfigGuard() *config.Config {
	return s.rules.Load()
}

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("POST /v1/check", s.handleCheck)
	mux.HandleFunc("POST /v1/reconcile", s.handleReconcile)
	mux.HandleFunc("GET /v1/quota/{key}", s.handleQuota)
	mux.HandleFunc("GET /healthz", s.handleHealthz)

	var handler http.Handler = mux
	handler = requestIDMiddleware(handler)
	handler = recoveryMiddleware(s.logger, handler)
	handler = loggingMiddleware(s.logger, "limiter", handler)

	return handler
}

type CheckRequest struct {
	Key  string  `json:"key"`
	Rule string  `json:"rule"`
	Cost float64 `json:"cost"`
}

type CheckResponse struct {
	Allowed       bool    `json:"allowed"`
	Remaining     float64 `json:"remaining"`
	ResetAtMS     int64   `json:"reset_at_ms"`
	ReservationID string  `json:"reservation_id,omitempty"`
	RetryAfterMS  int64   `json:"retry_after_ms,omitempty"`
}

func (s *Server) handleCheck(w http.ResponseWriter, r *http.Request) {
	cfg := s.rules.Load()
	reg := s.registry.Load()
	if cfg == nil || reg == nil {
		http.Error(w, "config unavailable", http.StatusServiceUnavailable)
		return
	}

	var req CheckRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	if req.Key == "" || req.Rule == "" || req.Cost < 0 {
		http.Error(w, "key, rule, and non-negative cost are required", http.StatusBadRequest)
		return
	}

	rule, ok := cfg.Rules[req.Rule]
	if !ok {
		http.Error(w, "unknown rule", http.StatusBadRequest)
		return
	}

	alg, ok := reg.Get(req.Rule)
	if !ok {
		http.Error(w, "algorithm not loaded", http.StatusInternalServerError)
		return
	}

	start := time.Now()
	decision, err := alg.Check(r.Context(), req.Key, req.Cost)
	s.metrics.CheckDuration.WithLabelValues(req.Rule).Observe(time.Since(start).Seconds())
	if err != nil {
		s.metrics.RedisErrorsTotal.WithLabelValues(req.Rule).Inc()
		s.handleRedisError(w, rule)
		return
	}

	resp := CheckResponse{
		Allowed:   decision.Allowed,
		Remaining: decision.Remaining,
		ResetAtMS: decision.ResetAt.UnixMilli(),
	}

	if !decision.Allowed {
		resp.RetryAfterMS = maxInt64(0, decision.ResetAt.UnixMilli()-time.Now().UnixMilli())
		s.metrics.CheckTotal.WithLabelValues(req.Rule, "deny").Inc()
		writeJSON(w, http.StatusTooManyRequests, resp)
		return
	}

	if rule.Algorithm == config.AlgoTokenBucket {
		record, err := s.reservations.Reserve(
			r.Context(),
			req.Key,
			req.Rule,
			req.Cost,
			time.Duration(rule.ReservationTTLSeconds)*time.Second,
		)
		if err != nil {
			s.metrics.RedisErrorsTotal.WithLabelValues(req.Rule).Inc()
			_ = alg.Adjust(r.Context(), req.Key, -req.Cost)
			http.Error(w, "reservation failed", http.StatusInternalServerError)
			return
		}
		s.metrics.ReservationsActive.Inc()
		resp.ReservationID = record.ID
	}

	s.metrics.CheckTotal.WithLabelValues(req.Rule, "allow").Inc()
	writeJSON(w, http.StatusOK, resp)
}

type ReconcileRequest struct {
	ReservationID string  `json:"reservation_id"`
	ActualCost    float64 `json:"actual_cost"`
}

type ReconcileResponse struct {
	OK bool `json:"ok"`
}

func (s *Server) handleReconcile(w http.ResponseWriter, r *http.Request) {
	cfg := s.rules.Load()
	reg := s.registry.Load()
	if cfg == nil || reg == nil {
		http.Error(w, "config unavailable", http.StatusServiceUnavailable)
		return
	}

	var req ReconcileRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	if req.ReservationID == "" || req.ActualCost < 0 {
		http.Error(w, "reservation_id and non-negative actual_cost are required", http.StatusBadRequest)
		return
	}

	record, err := s.reservations.Take(r.Context(), req.ReservationID)
	if err != nil {
		http.Error(w, "reservation lookup failed", http.StatusInternalServerError)
		return
	}
	if record == nil {
		writeJSON(w, http.StatusOK, ReconcileResponse{OK: true})
		return
	}
	s.metrics.ReservationsActive.Dec()

	if _, ok := cfg.Rules[record.Rule]; !ok {
		writeJSON(w, http.StatusOK, ReconcileResponse{OK: true})
		return
	}

	alg, ok := reg.Get(record.Rule)
	if !ok {
		http.Error(w, "algorithm not loaded", http.StatusInternalServerError)
		return
	}

	delta := req.ActualCost - record.ReservedCost
	if err := alg.Adjust(r.Context(), record.Key, delta); err != nil {
		s.metrics.RedisErrorsTotal.WithLabelValues(record.Rule).Inc()
		http.Error(w, "reconcile failed", http.StatusInternalServerError)
		return
	}

	writeJSON(w, http.StatusOK, ReconcileResponse{OK: true})
}

type QuotaRule struct {
	Name      string  `json:"name"`
	Remaining float64 `json:"remaining"`
	ResetAtMS int64   `json:"reset_at_ms"`
}

type QuotaResponse struct {
	Rules []QuotaRule `json:"rules"`
}

func (s *Server) handleQuota(w http.ResponseWriter, r *http.Request) {
	cfg := s.rules.Load()
	reg := s.registry.Load()
	if cfg == nil || reg == nil {
		http.Error(w, "config unavailable", http.StatusServiceUnavailable)
		return
	}

	key := r.PathValue("key")
	if key == "" {
		http.Error(w, "missing key", http.StatusBadRequest)
		return
	}

	response := QuotaResponse{Rules: make([]QuotaRule, 0, len(cfg.Rules))}
	for name := range cfg.Rules {
		alg, ok := reg.Get(name)
		if !ok {
			continue
		}
		decision, err := alg.Quota(r.Context(), key)
		if err != nil {
			s.metrics.RedisErrorsTotal.WithLabelValues(name).Inc()
			continue
		}
		response.Rules = append(response.Rules, QuotaRule{
			Name:      name,
			Remaining: decision.Remaining,
			ResetAtMS: decision.ResetAt.UnixMilli(),
		})
	}

	writeJSON(w, http.StatusOK, response)
}

func (s *Server) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	cfg := s.rules.Load()
	if cfg == nil {
		http.Error(w, "config unavailable", http.StatusServiceUnavailable)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"rule_version": cfg.Version,
	})
}

func (s *Server) handleRedisError(w http.ResponseWriter, rule config.Rule) {
	switch rule.OnRedisError {
	case config.FailOpen:
		writeJSON(w, http.StatusOK, CheckResponse{
			Allowed:   true,
			Remaining: 0,
			ResetAtMS: time.Now().UnixMilli(),
		})
	default:
		http.Error(w, "rate limiter unavailable", http.StatusServiceUnavailable)
	}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func LoadAndSwap(ctx context.Context, path string, s *Server) error {
	cfg, err := config.Load(path)
	if err != nil {
		return err
	}
	reg, err := algorithms.BuildRegistry(s.rdb, cfg)
	if err != nil {
		return fmt.Errorf("build registry: %w", err)
	}
	s.SwapConfig(cfg, reg)
	s.metrics.ConfigReloadTotal.WithLabelValues("success").Inc()
	return nil
}
