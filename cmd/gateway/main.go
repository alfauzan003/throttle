package main

import (
	"context"
	"flag"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/rs/zerolog"

	"github.com/habibalfauzan1/throttle/internal/gateway/auth"
	"github.com/habibalfauzan1/throttle/internal/gateway/oauth"
	"github.com/habibalfauzan1/throttle/internal/gateway/server"
	"github.com/habibalfauzan1/throttle/internal/store/postgres"
)

func mustEnv(k string) string {
	v := os.Getenv(k)
	if v == "" {
		panic("env " + k + " required")
	}
	return v
}

func main() {
	addr := flag.String("addr", ":8080", "HTTP listen addr")
	dbURL := flag.String("db", "postgres://throttle:throttle@localhost:5432/throttle?sslmode=disable", "Postgres URL")
	insecureCookies := flag.Bool("insecure-cookies", false, "emit non-Secure cookies (DEV ONLY)")
	flag.Parse()

	logger := zerolog.New(os.Stdout).With().Timestamp().Logger()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	db, err := postgres.Open(ctx, postgres.Config{URL: *dbURL})
	if err != nil {
		logger.Fatal().Err(err).Msg("db open")
	}
	defer db.Close()

	cache := auth.NewCache(10000, 5*time.Minute)
	listener, err := postgres.NewListener(ctx, db.Pool, "api_keys_changed")
	if err != nil {
		logger.Fatal().Err(err).Msg("listener")
	}
	defer listener.Close()

	go func() {
		if err := cache.ListenInvalidations(ctx, listener); err != nil {
			logger.Error().Err(err).Msg("invalidation listener stopped")
		}
	}()

	sessions := auth.NewSessions(auth.SessionConfig{
		Secret:   []byte(mustEnv("SESSION_SECRET")),
		TTL:      30 * 24 * time.Hour,
		Insecure: *insecureCookies,
	})

	gh := oauth.NewGithub(oauth.Config{
		ClientID:     mustEnv("GITHUB_CLIENT_ID"),
		ClientSecret: mustEnv("GITHUB_CLIENT_SECRET"),
		RedirectURL:  mustEnv("GITHUB_REDIRECT_URL"),
	}, db.Queries, sessions)

	srv := &server.Server{
		DB:       db,
		Sessions: sessions,
		Resolver: auth.NewResolver(db.Queries, cache),
		GithubOA: gh,
		Logger:   logger,
	}

	httpSrv := &http.Server{
		Addr:              *addr,
		Handler:           srv.Routes(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		logger.Info().Str("addr", *addr).Msg("gateway listening")
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Fatal().Err(err).Msg("http")
		}
	}()

	<-ctx.Done()
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shutdownCancel()
	_ = httpSrv.Shutdown(shutdownCtx)
}
