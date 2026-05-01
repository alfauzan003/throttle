package observability

import (
	"github.com/prometheus/client_golang/prometheus"
)

type Metrics struct {
	CheckDuration      *prometheus.HistogramVec
	CheckTotal         *prometheus.CounterVec
	RedisErrorsTotal   *prometheus.CounterVec
	ReservationsActive prometheus.Gauge
	ConfigReloadTotal  *prometheus.CounterVec
	HTTPRequestsTotal  *prometheus.CounterVec
}

func NewMetrics(reg prometheus.Registerer) *Metrics {
	m := &Metrics{
		CheckDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "limiter_check_duration_seconds",
			Help:    "Latency of limiter checks.",
			Buckets: prometheus.DefBuckets,
		}, []string{"rule"}),
		CheckTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "limiter_check_total",
			Help: "Number of limiter checks by rule and decision.",
		}, []string{"rule", "decision"}),
		RedisErrorsTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "limiter_redis_errors_total",
			Help: "Number of Redis errors by rule.",
		}, []string{"rule"}),
		ReservationsActive: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "limiter_reservations_active",
			Help: "Best-effort count of active reservations created by this process.",
		}),
		ConfigReloadTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "limiter_config_reload_total",
			Help: "Config reload outcomes.",
		}, []string{"result"}),
		HTTPRequestsTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "limiter_http_requests_total",
			Help: "HTTP requests by path and status class.",
		}, []string{"path", "status"}),
	}

	reg.MustRegister(
		m.CheckDuration,
		m.CheckTotal,
		m.RedisErrorsTotal,
		m.ReservationsActive,
		m.ConfigReloadTotal,
		m.HTTPRequestsTotal,
	)

	return m
}
