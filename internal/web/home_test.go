// Copyright 2026 The autopen Authors
// SPDX-License-Identifier: Apache-2.0

package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"forgejo.tailf3731.ts.net/gigawhat/autopen/internal/session"
)

// TestHomeRedirectLogin: unauthenticated GET / starts the A-1 OAuth web
// flow — 302 to the authorize URL with client_id/scope/state, a sealed
// state cookie with the A-42 attributes, and the pinned security headers.
func TestHomeRedirectLogin(t *testing.T) {
	em := newEmulator()
	tsv := newTestServer(t, em, lifecycleConfig(), 5, 20)

	rec := tsv.do(t, "GET", "/", "")

	if rec.Code != http.StatusFound {
		t.Fatalf("GET / status = %d, want 302", rec.Code)
	}
	loc := rec.Header().Get("Location")
	q, err := url.Parse(loc)
	if err != nil {
		t.Fatalf("Location: %v", err)
	}
	if q.Path != "/login/oauth/authorize" {
		t.Errorf("Location = %q, want path /login/oauth/authorize", loc)
	}
	vals := q.Query()
	if vals.Get("client_id") != "Iv1.test" || vals.Get("scope") != "read:user" || vals.Get("state") == "" {
		t.Errorf("authorize query = %v, want client_id=Iv1.test scope=read:user state=…", vals)
	}
	if vals.Get("redirect_uri") != "" {
		t.Errorf("authorize query carries redirect_uri = %q (A-1: omitted)", vals.Get("redirect_uri"))
	}

	state, ok := cookieFromResponse(t, rec, session.StateCookieName)
	if !ok {
		t.Fatal("no state cookie set")
	}
	if state.Path != "/" || !state.HttpOnly || !state.Secure || state.SameSite != http.SameSiteLaxMode {
		t.Errorf("state cookie attrs = %+v, want A-42 flags", state)
	}
	if state.MaxAge != 600 {
		t.Errorf("state cookie Max-Age = %d, want 600 (A-21)", state.MaxAge)
	}
	if state.Value != vals.Get("state") {
		t.Error("state cookie value does not match the authorize state")
	}
	checkHeaders(t, rec)
	tsv.checkAudit(t, 0)
}

// TestHomeForm: a signed-in visitor gets the form with login, CSRF and no
// inline script or style (A-33).
func TestHomeForm(t *testing.T) {
	em := newEmulator()
	tsv := newTestServer(t, em, lifecycleConfig(), 5, 20)
	cookie := sessionCookie(t, "alice", 42, "ghs_test_user_token", tsv.key)

	rec := tsv.do(t, "GET", "/", "", cookie)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET / with session status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "alice") {
		t.Error("form does not show the login")
	}
	req := httptest.NewRequest("GET", "/", nil)
	req.AddCookie(cookie)
	sess, err := session.Load(req, tsv.key)
	if err != nil {
		t.Fatalf("session round-trip: %v", err)
	}
	if !strings.Contains(body, `name="csrf" value="`+sess.CSRF+`"`) {
		t.Error("form does not carry the session CSRF token")
	}
	assertNoInlineAssets(t, body)
	checkHeaders(t, rec)
	if got := rec.Header().Get("Content-Type"); got != "text/html; charset=utf-8" {
		t.Errorf("Content-Type = %q", got)
	}
	tsv.checkAudit(t, 0)
}

// TestHomeSessionExpiredNotice: the notice banner renders the pinned
// REQ-38 text for the ?notice=session_expired redirect.
func TestHomeSessionExpiredNotice(t *testing.T) {
	em := newEmulator()
	tsv := newTestServer(t, em, lifecycleConfig(), 5, 20)
	cookie := sessionCookie(t, "alice", 42, "ghs_test_user_token", tsv.key)

	rec := tsv.do(t, "GET", "/?notice=session_expired", "", cookie)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "Your GitHub session expired. Please sign in again.") {
		t.Error("session-expired notice missing")
	}
}

// cookieFromResponse returns a response cookie by name.
func cookieFromResponse(t *testing.T, rec *httptest.ResponseRecorder, name string) (*http.Cookie, bool) {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == name {
			return c, true
		}
	}
	return nil, false
}
