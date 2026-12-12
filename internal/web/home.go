// Copyright 2026 The autopen Authors
// SPDX-License-Identifier: Apache-2.0

package web

import (
	"net/http"
	"net/url"
	"time"

	"forgejo.tailf3731.ts.net/gigawhat/autopen/internal/session"
)

// stateMaxAge pins the A-42 Max-Age of the OAuth state cookie (A-21: 10
// minutes). C3 provides NewState/ClearState only; C8 sets the cookie itself.
const stateMaxAge = int(10 * time.Minute / time.Second) // 600

// handleHome serves GET / (PLAN.md HTTP table): unauthenticated visitors
// get a fresh OAuth state cookie and a 302 to the GitHub App authorize
// URL; signed-in visitors get the form. Go 1.22 mux registers "/" as the
// whole site, so a non-root path that no more specific route claimed is a
// 404 here.
func (s *Server) handleHome(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	sess, err := session.Load(r, s.sessionKey)
	if err != nil {
		s.redirectLogin(w, r)
		return
	}
	s.render(w, r, http.StatusOK, pageForm, s.formPage(sess, r.URL.Query().Get("notice"), "", "", ""))
}

// redirectLogin starts the A-1 OAuth web flow: a fresh sealed state cookie
// (A-21/A-42) and a 302 to the authorize URL with client_id,
// scope=read:user and state. No redirect_uri is sent — the App-registered
// callback is authoritative (A-1).
func (s *Server) redirectLogin(w http.ResponseWriter, r *http.Request) {
	state, err := session.NewState(s.sessionKey)
	if err != nil {
		http.Error(w, "500 Internal Server Error", http.StatusInternalServerError)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     session.StateCookieName,
		Value:    state,
		Path:     "/",
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   stateMaxAge,
	})
	q := url.Values{}
	q.Set("client_id", s.cfg.GitHubClientID)
	q.Set("scope", "read:user")
	q.Set("state", state)
	http.Redirect(w, r, s.cfg.GitHubWebHost+"/login/oauth/authorize?"+q.Encode(), http.StatusFound)
}
