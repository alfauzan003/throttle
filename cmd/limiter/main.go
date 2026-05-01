package main

import (
	"context"
	"flag"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/rs/zerolog"

	"github.com/habibalfauzan1/throttle/internal/limiter/algorithms"
	limiterconfig "github.com/habibalfauzan1/throttle/internal/limiter/config"
	"github.com/habibalfauzan1/throttle/internal/limiter/observability"
	limiterredis "github.com/habibalfauzan1/throttle/internal/limiter/redis"
	"github.com/habibalfauzan1/throttle/internal/limiter/reservation"
	"github.com/habibalfauzan1/throttle/internal/limiter/server"
)

func main() {
	var (
		addr        = flag.String("addr", ":8081", "HTTP listen address")
		metricsAddr = flag.String("metrics-addr", ":8082", "Prometheus listen address")
		rulesPath   = flag.String("rules", "config/rules.yaml", "Rules YAML path")
		redisAddr   = flag.String("redis", "localhost:6379", "Redis address")
		redisDB     = flag.Int("redis-db", 0, "Redis DB")
		env         = flag.String("env", "dev", "Environment name")
	)
	flag.Parse()

	logger := observability.NewLogger(os.Stdout).With().Str("service", "limiter").Str("env", *env).Logger()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	rdb, err := limiterredis.New(limiterredis.Config{
		Addr: *redisAddr,
		DB:   *redisDB,
	})
	if err != nil {
		logger.Fatal().Err(err).Msg("connect redis")
	}
	defer func() { _ = rdb.Close() }()

	reg := prometheus.NewRegistry()
	reg.MustRegister(prometheus.NewGoCollector(), prometheus.NewProcessCollector(prometheus.ProcessCollectorOpts{}))
	metrics := observability.NewMetrics(reg)

	srv := server.New(rdb, logger, reservation.New(rdb), metrics)
	if err := server.LoadAndSwap(ctx, *rulesPath, srv); err != nil {
		logger.Fatal().Err(err).Msg("initial config load failed")
	}

	watcher := limiterconfig.NewWatcher(*rulesPath, 150*time.Millisecond)
	go func() {
		err := watcher.Run(ctx, func(cfg *limiterconfig.Config) error {
			registry, buildErr := algorithms.BuildRegistry(rdb, cfg)
			if buildErr != nil {
				return buildErr
			}
			srv.SwapConfig(cfg, registry)
			metrics.ConfigReloadTotal.WithLabelValues("success").Inc()
			logger.Info().Str("rule_version", cfg.Version).Msg("config loaded")
			return nil
		}, func(err error) {
			metrics.ConfigReloadTotal.WithLabelValues("error").Inc()
			logger.Warn().Err(err).Msg("config reload failed")
		})
		if err != nil {
			logger.Error().Err(err).Msg("config watcher stopped")
		}
	}()

	appServer := &http.Server{
		Addr:              *addr,
		Handler:           srv.Routes(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	metricsServer := &http.Server{
		Addr:              *metricsAddr,
		Handler:           promhttp.HandlerFor(reg, promhttp.HandlerOpts{}),
		ReadHeaderTimeout: 5 * time.Second,
	}

	go serveHTTP(logger, "http", appServer)
	go serveHTTP(logger, "metrics", metricsServer)

	<-ctx.Done()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = appServer.Shutdown(shutdownCtx)
	_ = metricsServer.Shutdown(shutdownCtx)
}

func serveHTTP(logger zerolog.Logger, name string, srv *http.Server) {
	logger.Info().Str("listener", name).Str("addr", srv.Addr).Msg("server listening")
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		logger.Fatal().Err(err).Str("listener", name).Msg("server exited")
	}
}
