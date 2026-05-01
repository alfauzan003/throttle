package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

type stubLookup struct {
	id  *Identity
	err error
}

func (s stubLookup) Lookup(ctx context.Context, plain string) (*Identity, error) {
	return s.id, s.err
}

func TestAPIKeyMiddlewareAcceptsValidKey(t *testing.T) {
	lookup := stubLookup{id: &Identity{UserID: 5}}
	h := APIKeyMiddleware(lookup)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, _ := IdentityFrom(r.Context())
		if id == nil || id.UserID != 5 {
			t.Errorf("identity not in context: %+v", id)
		}
		w.WriteHeader(http.StatusNoContent)
	}))

	req := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	req.Header.Set("Authorization", "Bearer ai_live_xxxxxxxxxxxxxxxxxxxxxxxxxx")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("got %d", rec.Code)
	}
}

func TestAPIKeyMiddlewareRejectsMissingHeader(t *testing.T) {
	h := APIKeyMiddleware(stubLookup{})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("should not pass")
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("got %d", rec.Code)
	}
}

func TestAPIKeyMiddlewareRejectsInvalidKey(t *testing.T) {
	h := APIKeyMiddleware(stubLookup{err: ErrInvalidKey})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("should not pass")
	}))
	req := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	req.Header.Set("Authorization", "Bearer ai_live_zzz")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("got %d", rec.Code)
	}
}

func TestSessionMiddlewareRoundTrip(t *testing.T) {
	s := NewSessions(SessionConfig{
		Secret:   []byte("12345678901234567890123456789012"),
		TTL:      time.Hour,
		Insecure: true,
	})
	w := httptest.NewRecorder()
	if err := s.Issue(w, &Identity{UserID: 9, GithubLogin: "u"}); err != nil {
		t.Fatal(err)
	}

	cookie := w.Result().Cookies()[0]
	h := SessionMiddleware(s)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, _ := IdentityFrom(r.Context())
		if id == nil || id.UserID != 9 {
			t.Errorf("identity not in context")
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	req := httptest.NewRequest("GET", "/api/me", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("got %d", rec.Code)
	}
}
