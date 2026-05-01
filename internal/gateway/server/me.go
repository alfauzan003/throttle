package server

import (
	"encoding/json"
	"net/http"

	"github.com/habibalfauzan1/throttle/internal/gateway/auth"
)

type meResponse struct {
	UserID      int64  `json:"user_id"`
	GithubLogin string `json:"github_login"`
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	id, _ := auth.IdentityFrom(r.Context())
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(meResponse{
		UserID:      id.UserID,
		GithubLogin: id.GithubLogin,
	})
}
