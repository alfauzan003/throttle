package server

import (
	"context"
	"crypto/subtle"
	"hash/fnv"
	"net/http"
	"net/mail"

	"github.com/habibalfauzan1/throttle/internal/gateway/auth"
	"github.com/habibalfauzan1/throttle/internal/store/postgres"
)

type AdminStore interface {
	UpsertUser(ctx context.Context, arg postgres.UpsertUserParams) (postgres.User, error)
	AssignQuotaRule(ctx context.Context, arg postgres.AssignQuotaRuleParams) error
	CreateAPIKey(ctx context.Context, arg postgres.CreateAPIKeyParams) (postgres.ApiKey, error)
}

type AdminHandler struct {
	token string
	store AdminStore
}

type issueKeyRequest struct {
	GithubLogin string `json:"github_login"`
	Email       string `json:"email"`
	KeyName     string `json:"key_name"`
}

type issueKeyResponse struct {
	UserID int64  `json:"user_id"`
	KeyID  int64  `json:"key_id"`
	Plain  string `json:"plain"`
	Prefix string `json:"prefix"`
	Last4  string `json:"last4"`
}

func NewAdminHandler(token string, store AdminStore) *AdminHandler {
	return &AdminHandler{token: token, store: store}
}

func (h *AdminHandler) IssueKey(w http.ResponseWriter, r *http.Request) {
	if h.token == "" {
		http.Error(w, "admin endpoint disabled", http.StatusForbidden)
		return
	}
	if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Admin-Token")), []byte(h.token)) != 1 {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if h.store == nil {
		http.Error(w, "db unavailable", http.StatusServiceUnavailable)
		return
	}

	var req issueKeyRequest
	if err := decodeJSON(r, &req); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	if req.GithubLogin == "" {
		http.Error(w, "github_login required", http.StatusBadRequest)
		return
	}
	if req.Email != "" {
		if _, err := mail.ParseAddress(req.Email); err != nil {
			http.Error(w, "invalid email", http.StatusBadRequest)
			return
		}
	}
	if req.KeyName == "" {
		req.KeyName = "demo"
	}

	user, err := h.store.UpsertUser(r.Context(), postgres.UpsertUserParams{
		GithubID:    syntheticGithubID(req.GithubLogin),
		GithubLogin: req.GithubLogin,
	})
	if err != nil {
		http.Error(w, "upsert user", http.StatusInternalServerError)
		return
	}

	for _, rule := range []string{"llm_spend_daily", "llm_spend_per_minute", "key_issuance_per_user"} {
		if err := h.store.AssignQuotaRule(r.Context(), postgres.AssignQuotaRuleParams{
			UserID:   user.ID,
			RuleName: rule,
		}); err != nil {
			http.Error(w, "assign quota", http.StatusInternalServerError)
			return
		}
	}

	gen, err := auth.GenerateKey()
	if err != nil {
		http.Error(w, "generate key", http.StatusInternalServerError)
		return
	}

	row, err := h.store.CreateAPIKey(r.Context(), postgres.CreateAPIKeyParams{
		UserID:     user.ID,
		Name:       req.KeyName,
		KeyPrefix:  gen.Prefix,
		KeyLast4:   gen.Last4,
		KeyHash:    gen.Hash,
		PrefixHash: auth.PrefixHash(gen.Plain),
	})
	if err != nil {
		http.Error(w, "create key", http.StatusInternalServerError)
		return
	}

	writeJSON(w, http.StatusOK, issueKeyResponse{
		UserID: user.ID,
		KeyID:  row.ID,
		Plain:  gen.Plain,
		Prefix: gen.Prefix,
		Last4:  gen.Last4,
	})
}

func syntheticGithubID(login string) int64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(login))
	id := int64(h.Sum64() & 0x7fffffffffffffff)
	if id == 0 {
		id = 1
	}
	return -id
}
