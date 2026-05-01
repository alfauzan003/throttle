package oauth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStartSetsStateCookieAndRedirects(t *testing.T) {
	h := NewGithub(Config{
		ClientID:     "abc",
		ClientSecret: "shh",
		RedirectURL:  "https://x/cb",
	}, nil, nil)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/auth/github", nil)
	h.Start(rec, req)

	if rec.Code != http.StatusFound {
		t.Fatalf("want 302, got %d", rec.Code)
	}
	loc := rec.Header().Get("Location")
	if !strings.Contains(loc, "github.com/login/oauth/authorize") {
		t.Fatalf("unexpected location: %s", loc)
	}
	if !strings.Contains(loc, "client_id=abc") {
		t.Fatalf("missing client_id in: %s", loc)
	}
	cookies := rec.Result().Cookies()
	if len(cookies) == 0 || cookies[0].Name != "throttle_oauth_state" {
		t.Fatal("state cookie not set")
	}
}

func TestCallbackRejectsMissingState(t *testing.T) {
	h := NewGithub(Config{
		ClientID:     "abc",
		ClientSecret: "shh",
		RedirectURL:  "https://x/cb",
	}, nil, nil)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/auth/github/callback?code=x&state=y", nil)
	h.Callback(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("want 400, got %d", rec.Code)
	}
}

func TestCallbackRejectsStateMismatch(t *testing.T) {
	h := NewGithub(Config{
		ClientID:     "abc",
		ClientSecret: "shh",
		RedirectURL:  "https://x/cb",
	}, nil, nil)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/auth/github/callback?code=x&state=other", nil)
	req.AddCookie(&http.Cookie{Name: "throttle_oauth_state", Value: "mine"})
	h.Callback(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("want 400, got %d", rec.Code)
	}
}
