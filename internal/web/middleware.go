// Copyright 2026 The autopen Authors
// SPDX-License-Identifier: Apache-2.0

package web

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"net/http"
	"time"
)

type ctxKey int

const (
	loggerKey ctxKey = iota
	requestIDKey
)

// csp is the pinned value (A-33): no inline script or style; the single
// embedded stylesheet is 'self'.
const csp = "default-src 'none'; style-src 'self'; img-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'"

// middleware applies the pinned chain (PLAN.md C8): request-id → security
// headers → metrics → route, on every route including unauthenticated and
// probe traffic.
func (s *Server) middleware(next http.Handler) http.Handler {
	return s.requestID(s.securityHeaders(s.metricsMiddleware(next)))
}

// requestID mints the per-request id — 16 random bytes, hex (A-20) — and
// returns it in X-Request-Id; the child logger carries it on every log
// line (REQ-18).
func (s *Server) requestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		buf := make([]byte, 16)
		if _, err := rand.Read(buf); err != nil {
			http.Error(w, "500 Internal Server Error", http.StatusInternalServerError)
			return
		}
		id := hex.EncodeToString(buf)
		w.Header().Set("X-Request-Id", id)
		log := slog.Default().With("request_id", id)
		ctx := context.WithValue(r.Context(), loggerKey, log)
		ctx = context.WithValue(ctx, requestIDKey, id)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// securityHeaders sets the pinned A-33 headers before the route runs, so
// every response carries them — including the mux's default 404/405.
func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

// statusRecorder captures the response status for the A-46 label.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// metricsMiddleware records the A-46 request counter and duration for every
// request.
func (s *Server) metricsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		start := time.Now()
		route := routeLabel(r.URL.Path)
		defer func() {
			s.m.observe(r.Method, route, rec.status, time.Since(start))
		}()
		next.ServeHTTP(rec, r)
	})
}

// requestIDFrom returns the A-20 id the request-id middleware minted.
func requestIDFrom(r *http.Request) string {
	id, _ := r.Context().Value(requestIDKey).(string)
	return id
}

// requestLog returns the per-request child logger (request_id on every
// line, REQ-18), falling back to the default logger.
func requestLog(r *http.Request) *slog.Logger {
	if l, ok := r.Context().Value(loggerKey).(*slog.Logger); ok {
		return l
	}
	return slog.Default()
}
