package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/rs/zerolog"

	"github.com/habibalfauzan1/throttle/internal/gateway/auth"
	"github.com/habibalfauzan1/throttle/internal/gateway/oauth"
)

type stubLookup struct {
	id  *auth.Identity
	err error
}

func (s stubLookup) Lookup(ctx context.Context, plain string) (*auth.Identity, error) {
	return s.id, s.err
}

func TestHealthz(t *testing.T) {
	srv := &Server{
		Resolver: stubLookup{},
		GithubOA: &oauth.GithubHandler{},
		Logger:   zerolog.Nop(),
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	srv.Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d", rec.Code)
	}
}

func TestEchoReturnsAuthenticatedIdentity(t *testing.T) {
	srv := &Server{
		Resolver: stubLookup{id: &auth.Identity{UserID: 1, KeyID: 2, GithubLogin: "octocat"}},
		GithubOA: &oauth.GithubHandler{},
		Logger:   zerolog.Nop(),
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/echo", nil)
	req.Header.Set("Authorization", "Bearer ai_live_xxxxxxxxxxxxxxxxxxxxxxxxxx")
	srv.Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d body=%s", rec.Code, rec.Body.String())
	}

	var body map[string]any
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body["github_login"] != "octocat" {
		t.Fatalf("unexpected response: %+v", body)
	}
}

func TestAuthRoutesReturnServiceUnavailableWithoutOAuthHandler(t *testing.T) {
	srv := &Server{
		Resolver: stubLookup{},
		Logger:   zerolog.Nop(),
	}

	for _, tc := range []struct {
		method string
		path   string
		want   int
	}{
		{method: http.MethodGet, path: "/api/auth/github", want: http.StatusServiceUnavailable},
		{method: http.MethodGet, path: "/api/auth/github/callback?code=x&state=y", want: http.StatusServiceUnavailable},
		{method: http.MethodPost, path: "/api/auth/logout", want: http.StatusNoContent},
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(tc.method, tc.path, nil)

		srv.Routes().ServeHTTP(rec, req)

		if rec.Code != tc.want {
			t.Fatalf("%s %s: want %d, got %d body=%s", tc.method, tc.path, tc.want, rec.Code, rec.Body.String())
		}
	}
}
