package server

import (
	"net/http"

	"github.com/habibalfauzan1/throttle/internal/gateway/auth"
)

func (s *Server) handleEcho(w http.ResponseWriter, r *http.Request) {
	id, _ := auth.IdentityFrom(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"user_id":      id.UserID,
		"key_id":       id.KeyID,
		"github_login": id.GithubLogin,
	})
}
