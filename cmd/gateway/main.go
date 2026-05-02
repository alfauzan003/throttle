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
	"github.com/habibalfauzan1/throttle/internal/gateway/limiter_client"
	"github.com/habibalfauzan1/throttle/internal/gateway/oauth"
	"github.com/habibalfauzan1/throttle/internal/gateway/providers"
	"github.com/habibalfauzan1/throttle/internal/gateway/reconcile_queue"
	"github.com/habibalfauzan1/throttle/internal/gateway/server"
	"github.com/habibalfauzan1/throttle/internal/gateway/usage_writer"
	"github.com/habibalfauzan1/throttle/internal/store/postgres"
)

func mustEnv(k string) string {
	v := os.Getenv(k)
	if v == "" {
		panic("env " + k + " required")
	}
	return v
}

func envOrDefault(k string, fallback string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return fallback
}

func oauthConfigFromEnv(logger zerolog.Logger) *oauth.Config {
	clientID := os.Getenv("GITHUB_CLIENT_ID")
	clientSecret := os.Getenv("GITHUB_CLIENT_SECRET")
	redirectURL := os.Getenv("GITHUB_REDIRECT_URL")

	switch {
	case clientID == "" && clientSecret == "" && redirectURL == "":
		logger.Warn().Msg("github oauth not configured; dashboard login disabled")
		return nil
	case clientID == "" || clientSecret == "" || redirectURL == "":
		logger.Warn().Msg("github oauth partially configured; dashboard login disabled")
		return nil
	default:
		return &oauth.Config{
			ClientID:     clientID,
			ClientSecret: clientSecret,
			RedirectURL:  redirectURL,
		}
	}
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

	var gh *oauth.GithubHandler
	if cfg := oauthConfigFromEnv(logger); cfg != nil {
		gh = oauth.NewGithub(*cfg, db.Queries, sessions)
	}

	pricingTable, err := providers.LoadPricing("config/pricing.yaml")
	if err != nil {
		logger.Fatal().Err(err).Msg("load pricing")
	}

	providerMap := make(map[string]providers.Provider)
	if apiKey := os.Getenv("GROQ_API_KEY"); apiKey != "" {
		providerMap["groq"] = providers.NewGroq(providers.HTTPConfig{
			BaseURL: envOrDefault("GROQ_BASE_URL", "https://api.groq.com"),
			APIKey:  apiKey,
		})
	}
	if apiKey := os.Getenv("TOGETHER_API_KEY"); apiKey != "" {
		providerMap["together"] = providers.NewTogether(providers.HTTPConfig{
			BaseURL: envOrDefault("TOGETHER_BASE_URL", "https://api.together.xyz"),
			APIKey:  apiKey,
		})
	}
	if apiKey := os.Getenv("GEMINI_API_KEY"); apiKey != "" {
		providerMap["gemini"] = providers.NewGemini(providers.HTTPConfig{
			BaseURL: envOrDefault("GEMINI_BASE_URL", "https://generativelanguage.googleapis.com"),
			APIKey:  apiKey,
		})
	}

	var registry *providers.Registry
	if len(providerMap) > 0 {
		registry, err = providers.NewRegistry(pricingTable, providerMap)
		if err != nil {
			logger.Fatal().Err(err).Msg("build provider registry")
		}
	} else {
		logger.Warn().Msg("no provider API keys configured; chat completions disabled")
	}

	var limiter *limiter_client.Client
	if limiterURL := os.Getenv("LIMITER_URL"); limiterURL != "" {
		limiter = limiter_client.New(limiter_client.Config{
			BaseURL:    limiterURL,
			Timeout:    2 * time.Second,
			MaxRetries: 1,
		})
	} else {
		logger.Warn().Msg("LIMITER_URL not set; chat completions disabled")
	}

	usageLogWriter := usage_writer.New(db.Queries, usage_writer.Config{
		Buffer:  256,
		Workers: 2,
	})
	defer usageLogWriter.Close()

	reconcileQueue, err := reconcile_queue.Open(envOrDefault("RECONCILE_QUEUE_PATH", "gateway-reconcile.db"), reconcile_queue.Config{
		FlushInterval: 5 * time.Second,
	})
	if err != nil {
		logger.Fatal().Err(err).Msg("open reconcile queue")
	}
	defer reconcileQueue.Close()
	if limiter != nil {
		reconcileQueue.Start(ctx, limiter)
	}

	srv := &server.Server{
		DB:         db,
		Queries:    db.Queries,
		Sessions:   sessions,
		Resolver:   auth.NewResolver(db.Queries, cache),
		GithubOA:   gh,
		Admin:      server.NewAdminHandler(os.Getenv("ADMIN_TOKEN"), db.Queries),
		Logger:     logger,
		Registry:   registry,
		Limiter:    limiter,
		Usage:      usageLogWriter,
		ReconcileQ: reconcileQueue,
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
