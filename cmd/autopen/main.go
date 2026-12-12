// Copyright 2026 The autopen Authors
// SPDX-License-Identifier: Apache-2.0

// Command autopen is the single break-glass binary (PLAN.md C9). It wires
// config.Load -> JSON slog to stdout -> ratelimit -> githubapp -> audit ->
// web, serves until SIGINT/SIGTERM, and drains in-flight requests with a
// 25 s timeout (REQ-46, A-27). It owns no handlers or config rules.
package main

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"forgejo.tailf3731.ts.net/gigawhat/autopen/internal/audit"
	"forgejo.tailf3731.ts.net/gigawhat/autopen/internal/config"
	"forgejo.tailf3731.ts.net/gigawhat/autopen/internal/githubapp"
	"forgejo.tailf3731.ts.net/gigawhat/autopen/internal/ratelimit"
	"forgejo.tailf3731.ts.net/gigawhat/autopen/internal/web"
)

// drainTimeout is 5 s under the k8s terminationGracePeriodSeconds of 30
// (A-27), so the process exits before the SIGKILL.
const drainTimeout = 25 * time.Second

func main() {
	os.Exit(run())
}

func run() int {
	cfg, err := config.Load()
	if err != nil {
		// JSON to stdout on startup failure too (REQ-49); the level is fixed
		// because cfg.LogLevel cannot be trusted when the config is invalid.
		fail := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelError}))
		fail.Error("invalid configuration, exiting", "error", err)
		return 1
	}

	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level(cfg.LogLevel)}))
	// The web middleware derives per-request child loggers from the default
	// (REQ-18: request_id on every line).
	slog.SetDefault(log)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	rl := ratelimit.New(cfg.RateUserPerHour, cfg.RateRepoPerHour)
	rl.Start(ctx)

	var shuttingDown atomic.Bool
	handler := web.New(cfg, githubapp.New(cfg), rl, audit.NewEmitter(log), prometheus.NewRegistry(), shuttingDown.Load)

	srv := &http.Server{Addr: cfg.Addr, Handler: handler}
	ln, err := net.Listen("tcp", cfg.Addr)
	if err != nil {
		log.Error("cannot bind listener, exiting", "addr", cfg.Addr, "error", err)
		return 1
	}
	log.Info("listening", "addr", cfg.Addr)

	serveErr := make(chan error, 1)
	go func() {
		serveErr <- srv.Serve(ln)
	}()

	select {
	case err := <-serveErr:
		log.Error("server terminated, exiting", "error", err)
		return 1
	case <-ctx.Done():
	}

	// Flip readiness before draining so the load balancer stops routing new
	// traffic while in-flight requests finish (REQ-46).
	shuttingDown.Store(true)
	log.Info("shutdown signal received, draining", "timeout", drainTimeout.String())

	drainCtx, cancel := context.WithTimeout(context.Background(), drainTimeout)
	defer cancel()
	if err := srv.Shutdown(drainCtx); err != nil {
		log.Error("drain did not complete in time, exiting", "error", err)
		return 1
	}
	log.Info("shutdown complete")
	return 0
}

// level maps the validated config.Level (C2: debug|info|warn|error) to slog.
func level(l config.Level) slog.Level {
	switch l {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default: // "info"
		return slog.LevelInfo
	}
}
