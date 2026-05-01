package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"
)

type ctxKey int

const ctxKeyIdentity ctxKey = 1

var ErrInvalidKey = errors.New("invalid api key")

type KeyLookup interface {
	Lookup(ctx context.Context, plain string) (*Identity, error)
}

func IdentityFrom(ctx context.Context) (*Identity, bool) {
	v, ok := ctx.Value(ctxKeyIdentity).(*Identity)
	return v, ok
}

func APIKeyMiddleware(lookup KeyLookup) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			plain := extractBearer(r.Header.Get("Authorization"))
			if plain == "" {
				writeJSONError(w, http.StatusUnauthorized, "missing api key")
				return
			}
			id, err := lookup.Lookup(r.Context(), plain)
			if err != nil {
				writeJSONError(w, http.StatusUnauthorized, "invalid api key")
				return
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKeyIdentity, id)))
		})
	}
}

func SessionMiddleware(s *Sessions) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id, err := s.Parse(r)
			if err != nil {
				writeJSONError(w, http.StatusUnauthorized, "not signed in")
				return
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKeyIdentity, id)))
		})
	}
}

func extractBearer(header string) string {
	const prefix = "Bearer "
	if !strings.HasPrefix(header, prefix) {
		return ""
	}
	return strings.TrimSpace(header[len(prefix):])
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(`{"error":"` + msg + `"}`))
}
