package auth

import (
	"fmt"
	"net/http"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

type SessionConfig struct {
	Secret     []byte
	TTL        time.Duration
	CookieName string
	Insecure   bool
}

type Sessions struct {
	cfg SessionConfig
}

type sessionClaims struct {
	UserID      int64  `json:"user_id"`
	GithubLogin string `json:"github_login"`
	jwt.RegisteredClaims
}

func NewSessions(cfg SessionConfig) *Sessions {
	if cfg.CookieName == "" {
		cfg.CookieName = "throttle_session"
	}
	if cfg.TTL == 0 {
		cfg.TTL = 30 * 24 * time.Hour
	}
	return &Sessions{cfg: cfg}
}

func (s *Sessions) Issue(w http.ResponseWriter, id *Identity) error {
	now := time.Now()
	claims := sessionClaims{
		UserID:      id.UserID,
		GithubLogin: id.GithubLogin,
		RegisteredClaims: jwt.RegisteredClaims{
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(s.cfg.TTL)),
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := token.SignedString(s.cfg.Secret)
	if err != nil {
		return fmt.Errorf("sign session: %w", err)
	}

	http.SetCookie(w, &http.Cookie{
		Name:     s.cfg.CookieName,
		Value:    signed,
		Path:     "/",
		HttpOnly: true,
		Secure:   !s.cfg.Insecure,
		SameSite: http.SameSiteLaxMode,
		Expires:  now.Add(s.cfg.TTL),
	})
	return nil
}

func (s *Sessions) Parse(r *http.Request) (*Identity, error) {
	cookie, err := r.Cookie(s.cfg.CookieName)
	if err != nil {
		return nil, fmt.Errorf("read session cookie: %w", err)
	}

	token, err := jwt.ParseWithClaims(cookie.Value, &sessionClaims{}, func(token *jwt.Token) (any, error) {
		if token.Method != jwt.SigningMethodHS256 {
			return nil, fmt.Errorf("unexpected signing method: %s", token.Method.Alg())
		}
		return s.cfg.Secret, nil
	})
	if err != nil {
		return nil, fmt.Errorf("parse session: %w", err)
	}

	claims, ok := token.Claims.(*sessionClaims)
	if !ok || !token.Valid {
		return nil, fmt.Errorf("invalid session claims")
	}

	return &Identity{
		UserID:      claims.UserID,
		GithubLogin: claims.GithubLogin,
	}, nil
}

func (s *Sessions) Clear(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     s.cfg.CookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   !s.cfg.Insecure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}
