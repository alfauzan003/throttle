package server

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/habibalfauzan1/throttle/internal/gateway/auth"
	"github.com/habibalfauzan1/throttle/internal/store/postgres"
)

type createKeyRequest struct {
	Name string `json:"name"`
}

type createKeyResponse struct {
	ID        int64  `json:"id"`
	PlainOnce string `json:"plain"`
	Prefix    string `json:"prefix"`
	Last4     string `json:"last4"`
	Name      string `json:"name"`
}

type keyListItem struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Prefix    string `json:"prefix"`
	Last4     string `json:"last4"`
	Revoked   bool   `json:"revoked"`
	CreatedAt string `json:"created_at"`
}

func (s *Server) handleCreateKey(w http.ResponseWriter, r *http.Request) {
	id, _ := auth.IdentityFrom(r.Context())
	queries := s.queryStore()
	if queries == nil {
		http.Error(w, "db unavailable", http.StatusServiceUnavailable)
		return
	}

	var req createKeyRequest
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.Name == "" {
		req.Name = "default"
	}

	gen, err := auth.GenerateKey()
	if err != nil {
		http.Error(w, "generate", http.StatusInternalServerError)
		return
	}

	row, err := queries.CreateAPIKey(r.Context(), postgres.CreateAPIKeyParams{
		UserID:     id.UserID,
		Name:       req.Name,
		KeyPrefix:  gen.Prefix,
		KeyLast4:   gen.Last4,
		KeyHash:    gen.Hash,
		PrefixHash: auth.PrefixHash(gen.Plain),
	})
	if err != nil {
		http.Error(w, "create", http.StatusInternalServerError)
		return
	}

	writeJSON(w, http.StatusOK, createKeyResponse{
		ID:        row.ID,
		PlainOnce: gen.Plain,
		Prefix:    gen.Prefix,
		Last4:     gen.Last4,
		Name:      row.Name,
	})
}

func (s *Server) handleListKeys(w http.ResponseWriter, r *http.Request) {
	id, _ := auth.IdentityFrom(r.Context())
	queries := s.queryStore()
	if queries == nil {
		http.Error(w, "db unavailable", http.StatusServiceUnavailable)
		return
	}

	rows, err := queries.ListUserKeys(r.Context(), id.UserID)
	if err != nil {
		http.Error(w, "list", http.StatusInternalServerError)
		return
	}

	out := make([]keyListItem, 0, len(rows))
	for _, row := range rows {
		out = append(out, keyListItem{
			ID:        row.ID,
			Name:      row.Name,
			Prefix:    row.KeyPrefix,
			Last4:     row.KeyLast4,
			Revoked:   row.RevokedAt != nil,
			CreatedAt: row.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{"keys": out})
}

func (s *Server) handleRevokeKey(w http.ResponseWriter, r *http.Request) {
	id, _ := auth.IdentityFrom(r.Context())
	queries := s.queryStore()
	if queries == nil {
		http.Error(w, "db unavailable", http.StatusServiceUnavailable)
		return
	}

	idStr := r.PathValue("id")
	keyID, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		http.Error(w, "bad id", http.StatusBadRequest)
		return
	}

	if err := queries.RevokeAPIKey(r.Context(), postgres.RevokeAPIKeyParams{
		ID:     keyID,
		UserID: id.UserID,
	}); err != nil {
		http.Error(w, "revoke", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}
