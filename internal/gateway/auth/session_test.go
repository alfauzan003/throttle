package auth

import (
	"net/http/httptest"
	"testing"
	"time"
)

func TestSessionIssueAndParse(t *testing.T) {
	s := NewSessions(SessionConfig{
		Secret:     []byte("test-secret-32bytes-long-or-more!"),
		TTL:        time.Hour,
		CookieName: "throttle_session",
	})

	w := httptest.NewRecorder()
	if err := s.Issue(w, &Identity{UserID: 7, GithubLogin: "octocat"}); err != nil {
		t.Fatal(err)
	}

	resp := w.Result()
	cookies := resp.Cookies()
	if len(cookies) == 0 {
		t.Fatal("no cookie set")
	}
	if !cookies[0].HttpOnly || !cookies[0].Secure {
		t.Fatal("cookie must be HttpOnly and Secure")
	}

	req := httptest.NewRequest("GET", "/", nil)
	req.AddCookie(cookies[0])
	id, err := s.Parse(req)
	if err != nil {
		t.Fatal(err)
	}
	if id.UserID != 7 || id.GithubLogin != "octocat" {
		t.Fatalf("round-trip mismatch: %+v", id)
	}
}

func TestSessionRejectsExpiredToken(t *testing.T) {
	s := NewSessions(SessionConfig{
		Secret:     []byte("test-secret-32bytes-long-or-more!"),
		TTL:        -time.Second,
		CookieName: "throttle_session",
	})

	w := httptest.NewRecorder()
	if err := s.Issue(w, &Identity{UserID: 1}); err != nil {
		t.Fatal(err)
	}

	cookie := w.Result().Cookies()[0]
	req := httptest.NewRequest("GET", "/", nil)
	req.AddCookie(cookie)
	if _, err := s.Parse(req); err == nil {
		t.Fatal("expected error for expired token")
	}
}

func TestSessionRejectsTamperedToken(t *testing.T) {
	s := NewSessions(SessionConfig{
		Secret:     []byte("test-secret-32bytes-long-or-more!"),
		TTL:        time.Hour,
		CookieName: "throttle_session",
	})

	w := httptest.NewRecorder()
	if err := s.Issue(w, &Identity{UserID: 1}); err != nil {
		t.Fatal(err)
	}

	cookie := w.Result().Cookies()[0]
	cookie.Value = cookie.Value[:len(cookie.Value)-3] + "bad"
	req := httptest.NewRequest("GET", "/", nil)
	req.AddCookie(cookie)
	if _, err := s.Parse(req); err == nil {
		t.Fatal("expected error for tampered token")
	}
}

func TestSessionClear(t *testing.T) {
	s := NewSessions(SessionConfig{
		Secret:     []byte("test-secret-32bytes-long-or-more!"),
		TTL:        time.Hour,
		CookieName: "throttle_session",
	})

	w := httptest.NewRecorder()
	s.Clear(w)
	cookies := w.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatal("expected clear cookie to be set")
	}
	if cookies[0].MaxAge != -1 {
		t.Fatalf("clear cookie must have MaxAge=-1, got %d", cookies[0].MaxAge)
	}
}
