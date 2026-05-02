package server

import (
	"context"
	"net/http"

	"github.com/rs/zerolog"

	"github.com/habibalfauzan1/throttle/internal/gateway/auth"
	"github.com/habibalfauzan1/throttle/internal/gateway/limiter_client"
	"github.com/habibalfauzan1/throttle/internal/gateway/oauth"
	"github.com/habibalfauzan1/throttle/internal/gateway/providers"
	"github.com/habibalfauzan1/throttle/internal/store/postgres"
)

type Server struct {
	DB         *postgres.DB
	Queries    QueryStore
	Sessions   *auth.Sessions
	Resolver   auth.KeyLookup
	GithubOA   *oauth.GithubHandler
	Admin      *AdminHandler
	Logger     zerolog.Logger
	Registry   ModelCatalog
	Limiter    Limiter
	Usage      UsageLogger
	ReconcileQ ReconcileQueue
}

type ModelResolver interface {
	Resolve(model string) (providers.ResolvedModel, error)
}

type ModelCatalog interface {
	ModelResolver
	Models() []string
}

type QueryStore interface {
	CreateAPIKey(ctx context.Context, arg postgres.CreateAPIKeyParams) (postgres.ApiKey, error)
	ListUserKeys(ctx context.Context, userID int64) ([]postgres.ListUserKeysRow, error)
	RevokeAPIKey(ctx context.Context, arg postgres.RevokeAPIKeyParams) error
	GetUsageDailyForUser(ctx context.Context, arg postgres.GetUsageDailyForUserParams) ([]postgres.GetUsageDailyForUserRow, error)
	GetRecentUsageForUser(ctx context.Context, arg postgres.GetRecentUsageForUserParams) ([]postgres.GetRecentUsageForUserRow, error)
	ListUserQuotaRules(ctx context.Context, userID int64) ([]string, error)
	GetPublicMetricsSummary(ctx context.Context, interval string) (postgres.GetPublicMetricsSummaryRow, error)
	GetPublicRequestsTimeline(ctx context.Context, interval string) ([]postgres.GetPublicRequestsTimelineRow, error)
	GetPublicTopModels(ctx context.Context, arg postgres.GetPublicTopModelsParams) ([]postgres.GetPublicTopModelsRow, error)
}

type Limiter interface {
	Check(rctx context.Context, req limiter_client.CheckRequest) (limiter_client.CheckResponse, error)
	Reconcile(ctx context.Context, reservationID string, actualCost float64) error
	Quota(ctx context.Context, key string) (limiter_client.QuotaResponse, error)
}

type UsageLogger interface {
	WriteAsync(row postgres.InsertUsageLogParams) bool
}

type ReconcileQueue interface {
	Enqueue(reservationID string, actualCost float64) error
}

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()

	s.registerAuthRoutes(mux)

	sessionAuth := auth.SessionMiddleware(s.Sessions)
	mux.Handle("GET /api/me", sessionAuth(http.HandlerFunc(s.handleMe)))
	mux.Handle("POST /api/keys", sessionAuth(http.HandlerFunc(s.handleCreateKey)))
	mux.Handle("GET /api/keys", sessionAuth(http.HandlerFunc(s.handleListKeys)))
	mux.Handle("DELETE /api/keys/{id}", sessionAuth(http.HandlerFunc(s.handleRevokeKey)))
	mux.Handle("GET /api/usage", sessionAuth(http.HandlerFunc(s.handleUsage)))
	mux.Handle("GET /api/usage/recent", sessionAuth(http.HandlerFunc(s.handleRecentUsage)))
	mux.Handle("GET /api/quotas", sessionAuth(http.HandlerFunc(s.handleQuotas)))
	mux.HandleFunc("GET /api/public/metrics", s.handlePublicMetrics)
	if s.Admin != nil {
		mux.HandleFunc("POST /api/admin/issue-key", s.Admin.IssueKey)
	}

	apiKeyAuth := auth.APIKeyMiddleware(s.Resolver)
	mux.Handle("POST /v1/echo", apiKeyAuth(http.HandlerFunc(s.handleEcho)))
	mux.Handle("POST /v1/chat/completions", apiKeyAuth(http.HandlerFunc(s.handleChatCompletions)))
	mux.HandleFunc("GET /v1/models", s.handleModels)

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	})

	return mux
}

func (s *Server) registerAuthRoutes(mux *http.ServeMux) {
	if s.GithubOA != nil {
		mux.HandleFunc("GET /api/auth/github", s.GithubOA.Start)
		mux.HandleFunc("GET /api/auth/github/callback", s.GithubOA.Callback)
		mux.HandleFunc("POST /api/auth/logout", s.GithubOA.Logout)
		return
	}

	mux.HandleFunc("GET /api/auth/github", authRouteDisabled)
	mux.HandleFunc("GET /api/auth/github/callback", authRouteDisabled)
	mux.HandleFunc("POST /api/auth/logout", authLogoutNoop)
}

func authRouteDisabled(w http.ResponseWriter, r *http.Request) {
	http.Error(w, "github oauth is not configured", http.StatusServiceUnavailable)
}

func authLogoutNoop(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) queryStore() QueryStore {
	if s.Queries != nil {
		return s.Queries
	}
	if s.DB != nil {
		return s.DB.Queries
	}
	return nil
}
