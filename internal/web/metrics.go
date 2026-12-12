// Copyright 2026 The autopen Authors
// SPDX-License-Identifier: Apache-2.0

package web

import (
	"net/http"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// metrics is the A-46 self-monitoring set on the caller's dedicated
// registry (REQ-45): request rate, outcome-code counters and the latency
// histogram. Infra self-monitoring only — no alerting or dashboards
// (OOS-4, OOS-16).
type metrics struct {
	registry  *prometheus.Registry
	requests  *prometheus.CounterVec
	outcomes  *prometheus.CounterVec
	durations *prometheus.HistogramVec
}

// durationBuckets span KPI 1's 30 s bound (A-46).
var durationBuckets = []float64{0.25, 0.5, 1, 2.5, 5, 10, 15, 20, 30}

func newMetrics(reg *prometheus.Registry) *metrics {
	m := &metrics{
		registry: reg,
		requests: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Name: "autopen_requests_total",
				Help: "Requests received, by method, route and status.",
			},
			[]string{"method", "route", "status"},
		),
		outcomes: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Name: "autopen_outcomes_total",
				Help: "Break-glass request outcomes, by outcome code.",
			},
			[]string{"code"},
		),
		durations: prometheus.NewHistogramVec(
			prometheus.HistogramOpts{
				Name:    "autopen_request_duration_seconds",
				Help:    "Request latency, by route.",
				Buckets: durationBuckets,
			},
			[]string{"route"},
		),
	}
	reg.MustRegister(m.requests, m.outcomes, m.durations)
	return m
}

// routeLabel maps a request path to the pinned A-46 label set.
func routeLabel(path string) string {
	switch path {
	case "/", "/login/callback", "/requests", "/logout", "/healthz", "/readyz", "/metrics":
		return path
	case "/static/style.css":
		return "/static"
	default:
		return "other"
	}
}

// observe records one request (A-46).
func (m *metrics) observe(method, route string, status int, d time.Duration) {
	m.requests.WithLabelValues(method, route, strconv.Itoa(status)).Inc()
	m.durations.WithLabelValues(route).Observe(d.Seconds())
}

// outcome records one audited break-glass outcome (A-46: one increment per
// audited request).
func (m *metrics) outcome(code string) {
	m.outcomes.WithLabelValues(code).Inc()
}

// handleMetrics serves GET /metrics (A-23/A-47: unauthenticated on the
// listener, excluded from the Ingress).
func (m *metrics) handleMetrics(w http.ResponseWriter, r *http.Request) {
	promhttp.HandlerFor(m.registry, promhttp.HandlerOpts{}).ServeHTTP(w, r)
}
