package oauth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"golang.org/x/oauth2"
	githubendpoint "golang.org/x/oauth2/github"

	"github.com/habibalfauzan1/throttle/internal/gateway/auth"
	"github.com/habibalfauzan1/throttle/internal/store/postgres"
)

type GithubHandler struct {
	cfg             *oauth2.Config
	q               *postgres.Queries
	sessions        *auth.Sessions
	stateCookieName string
}

type Config struct {
	ClientID     string
	ClientSecret string
	RedirectURL  string
}

type githubUser struct {
	ID        int64  `json:"id"`
	Login     string `json:"login"`
	AvatarURL string `json:"avatar_url"`
}

func NewGithub(cfg Config, q *postgres.Queries, s *auth.Sessions) *GithubHandler {
	return &GithubHandler{
		cfg: &oauth2.Config{
			ClientID:     cfg.ClientID,
			ClientSecret: cfg.ClientSecret,
			RedirectURL:  cfg.RedirectURL,
			Scopes:       []string{"read:user"},
			Endpoint:     githubendpoint.Endpoint,
		},
		q:               q,
		sessions:        s,
		stateCookieName: "throttle_oauth_state",
	}
}

func (h *GithubHandler) Start(w http.ResponseWriter, r *http.Request) {
	state := randHex(16)
	http.SetCookie(w, &http.Cookie{
		Name:     h.stateCookieName,
		Value:    state,
		Path:     "/",
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int((10 * time.Minute).Seconds()),
	})
	http.Redirect(w, r, h.cfg.AuthCodeURL(state), http.StatusFound)
}

func (h *GithubHandler) Callback(w http.ResponseWriter, r *http.Request) {
	stateCookie, err := r.Cookie(h.stateCookieName)
	if err != nil {
		http.Error(w, "missing state", http.StatusBadRequest)
		return
	}
	if r.URL.Query().Get("state") != stateCookie.Value {
		http.Error(w, "state mismatch", http.StatusBadRequest)
		return
	}

	tok, err := h.cfg.Exchange(r.Context(), r.URL.Query().Get("code"))
	if err != nil {
		http.Error(w, "oauth exchange failed", http.StatusBadGateway)
		return
	}
	gh, err := fetchGithubUser(r.Context(), tok)
	if err != nil {
		http.Error(w, "github fetch failed", http.StatusBadGateway)
		return
	}
	user, err := h.q.UpsertUser(r.Context(), postgres.UpsertUserParams{
		GithubID:    gh.ID,
		GithubLogin: gh.Login,
		AvatarUrl:   ptr(gh.AvatarURL),
	})
	if err != nil {
		http.Error(w, "db error", http.StatusInternalServerError)
		return
	}

	for _, rule := range []string{"llm_spend_daily", "llm_spend_per_minute", "key_issuance_per_user"} {
		_ = h.q.AssignQuotaRule(r.Context(), postgres.AssignQuotaRuleParams{
			UserID:   user.ID,
			RuleName: rule,
		})
	}
	if err := h.sessions.Issue(w, &auth.Identity{UserID: user.ID, GithubLogin: user.GithubLogin}); err != nil {
		http.Error(w, "session error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/app", http.StatusFound)
}

func (h *GithubHandler) Logout(w http.ResponseWriter, r *http.Request) {
	h.sessions.Clear(w)
	w.WriteHeader(http.StatusNoContent)
}

func fetchGithubUser(ctx context.Context, tok *oauth2.Token) (*githubUser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/user", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "token "+tok.AccessToken)
	req.Header.Set("Accept", "application/vnd.github+json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("github status %d", resp.StatusCode)
	}

	var user githubUser
	if err := json.NewDecoder(resp.Body).Decode(&user); err != nil {
		return nil, err
	}
	return &user, nil
}

func randHex(n int) string {
	buf := make([]byte, n)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}

func ptr[T any](v T) *T { return &v }
