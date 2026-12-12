// Copyright 2026 The autopen Authors
// SPDX-License-Identifier: Apache-2.0

// Package web is autopen's HTTP orchestrator (PLAN.md C8): the route
// table, the pinned middleware chain (request-id → security headers →
// metrics), the break-glass request lifecycle and the server-rendered UI.
// It is the only package with a broad import fan-out — config, session,
// githubapp, policy, audit and ratelimit are all callees; no policy,
// GitHub, crypto or quota logic lives here. The UI is server-rendered
// html/template with one embedded stylesheet and no JavaScript (REQ-21,
// A-33); the A-52 user-facing messages live in pages.go and the templates.
package web

import (
	"html/template"
	"net/http"

	"github.com/prometheus/client_golang/prometheus"

	"forgejo.tailf3731.ts.net/gigawhat/autopen/internal/audit"
	"forgejo.tailf3731.ts.net/gigawhat/autopen/internal/config"
	"forgejo.tailf3731.ts.net/gigawhat/autopen/internal/githubapp"
	"forgejo.tailf3731.ts.net/gigawhat/autopen/internal/ratelimit"
	"forgejo.tailf3731.ts.net/gigawhat/autopen/internal/session"
)

// Server is the C8 orchestrator state: the validated config, the session
// sealing key, the single GitHub client, the in-memory limiter, the audit
// emitter, the A-46 metrics, the parsed templates, and the C9 shutdown
// flag feeding /readyz.
type Server struct {
	cfg          config.Config
	sessionKey   []byte
	gh           *githubapp.Client
	rl           *ratelimit.Limiter
	au           *audit.Emitter
	m            *metrics
	pages        map[string]*template.Template
	shuttingDown func() bool
}

// parseTemplates builds one template set per page. Each page file
// redefines the base's title/content blocks, so a single shared set would
// let the last-parsed page win for all of them (A-33/REQ-21).
func parseTemplates() map[string]*template.Template {
	pages := map[string]*template.Template{}
	for page, file := range map[string]string{
		pageForm:    "form.tmpl",
		pageResult:  "result.tmpl",
		pageSuccess: "success.tmpl",
		pageNotice:  "notice.tmpl",
	} {
		pages[page] = template.Must(template.New(file).ParseFS(assets, "templates/base.tmpl", "templates/"+file))
	}
	return pages
}

// New builds the orchestrator and returns the fully wrapped route table
// (PLAN.md C8): exactly the eight HTTP-table routes behind the pinned
// middleware chain.
func New(cfg config.Config, gh *githubapp.Client, rl *ratelimit.Limiter, au *audit.Emitter,
	reg *prometheus.Registry, shuttingDown func() bool) http.Handler {
	s := &Server{
		cfg:          cfg,
		sessionKey:   cfg.SessionKey,
		gh:           gh,
		rl:           rl,
		au:           au,
		m:            newMetrics(reg),
		pages:        parseTemplates(),
		shuttingDown: shuttingDown,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /", s.handleHome)
	mux.HandleFunc("GET /login/callback", s.handleCallback)
	mux.HandleFunc("POST /requests", s.handleRequests)
	mux.HandleFunc("POST /logout", s.handleLogout)
	mux.HandleFunc("GET /healthz", s.handleHealthz)
	mux.HandleFunc("GET /readyz", s.handleReadyz)
	mux.HandleFunc("GET /metrics", s.m.handleMetrics)
	mux.HandleFunc("GET /static/style.css", s.handleStatic)
	return s.middleware(mux)
}

// handleHealthz is the liveness probe (REQ-44): always 200.
func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte("ok"))
}

// handleReadyz is the readiness probe (A-23/OOS-24): 200 iff the config
// still validates — which re-checks the App key parses — and the service
// is not shutting down. It never calls GitHub.
func (s *Server) handleReadyz(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	if err := s.cfg.Valid(); err == nil && !s.shuttingDown() {
		_, _ = w.Write([]byte("ready"))
		return
	}
	w.WriteHeader(http.StatusServiceUnavailable)
	_, _ = w.Write([]byte("unready"))
}

// handleStatic serves the one embedded stylesheet (A-33: style-src 'self';
// the HTTP table's /static/style.css row).
func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	data, err := assets.ReadFile("static/style.css")
	if err != nil {
		http.Error(w, "404 Not Found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	_, _ = w.Write(data)
}

// handleLogout clears the session cookie and redirects to login (A-24:
// POST with the CSRF token, from a button on authenticated pages).
func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	sess, err := session.Load(r, s.sessionKey)
	if err != nil {
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}
	if !session.CheckCSRF(sess.CSRF, r.FormValue("csrf")) {
		requestLog(r).Warn("csrf check failed")
		http.Error(w, "403 Forbidden", http.StatusForbidden)
		return
	}
	sess.Clear(w)
	http.Redirect(w, r, "/", http.StatusFound)
}
