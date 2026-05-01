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
	Sessions   *auth.Sessions
	Resolver   auth.KeyLookup
	GithubOA   *oauth.GithubHandler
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

type Limiter interface {
	Check(rctx context.Context, req limiter_client.CheckRequest) (limiter_client.CheckResponse, error)
	Reconcile(ctx context.Context, reservationID string, actualCost float64) error
}

type UsageLogger interface {
	WriteAsync(row postgres.InsertUsageLogParams) bool
}

type ReconcileQueue interface {
	Enqueue(reservationID string, actualCost float64) error
}

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/auth/github", s.GithubOA.Start)
	mux.HandleFunc("GET /api/auth/github/callback", s.GithubOA.Callback)
	mux.HandleFunc("POST /api/auth/logout", s.GithubOA.Logout)

	sessionAuth := auth.SessionMiddleware(s.Sessions)
	mux.Handle("GET /api/me", sessionAuth(http.HandlerFunc(s.handleMe)))
	mux.Handle("POST /api/keys", sessionAuth(http.HandlerFunc(s.handleCreateKey)))
	mux.Handle("GET /api/keys", sessionAuth(http.HandlerFunc(s.handleListKeys)))
	mux.Handle("DELETE /api/keys/{id}", sessionAuth(http.HandlerFunc(s.handleRevokeKey)))

	apiKeyAuth := auth.APIKeyMiddleware(s.Resolver)
	mux.Handle("POST /v1/echo", apiKeyAuth(http.HandlerFunc(s.handleEcho)))
	mux.Handle("POST /v1/chat/completions", apiKeyAuth(http.HandlerFunc(s.handleChatCompletions)))
	mux.HandleFunc("GET /v1/models", s.handleModels)

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	})

	return mux
}
