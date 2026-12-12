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

// callbackSetup returns a server + a valid sealed state cookie for callback
// tests. The emulator's OAuth and user routes are happy-path by default.
func callbackSetup(t *testing.T) (*testServer, *ghEmulator, *http.Cookie) {
	t.Helper()
	em := newEmulator()
	tsv := newTestServer(t, em, oauthConfig(), 5, 20)
	return tsv, em, stateCookieFor(t, tsv.key)
}

// assertNoSession asserts the callback created no session cookie (A-11:
// every non-success path is session-less).
func assertNoSession(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == session.SessionCookieName {
			t.Error("callback set a session cookie")
		}
	}
}

// TestCallbackCancelled: ?error=… renders the pinned cancelled page (200),
// clears the state cookie, creates no session, and audits nothing.
func TestCallbackCancelled(t *testing.T) {
	tsv, _, state := callbackSetup(t)

	rec := tsv.do(t, "GET", "/login/callback?error=access_denied&state="+url.QueryEscape(state.Value), "", state)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "Sign-in was cancelled. You can try again.") {
		t.Error("pinned cancelled message missing")
	}
	assertNoSession(t, rec)
	assertStateCleared(t, rec)
	checkHeaders(t, rec)
	tsv.checkAudit(t, 0)
}

// TestCallbackStateMismatch: a ?state that does not match the sealed cookie
// is a 400 with no session and no audit (REQ-37).
func TestCallbackStateMismatch(t *testing.T) {
	tsv, _, state := callbackSetup(t)

	rec := tsv.do(t, "GET", "/login/callback?code=abc&state=tampered", "", state)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	assertNoSession(t, rec)
	tsv.checkAudit(t, 0)
}

// TestCallbackMissingStateCookie: no state cookie at all → 400 (REQ-37).
func TestCallbackMissingStateCookie(t *testing.T) {
	tsv, em, _ := callbackSetup(t)

	rec := tsv.do(t, "GET", "/login/callback?code=abc&state=anything", "")

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	assertNoSession(t, rec)
	tsv.checkAudit(t, 0)
	_ = em
}

// TestCallbackMissingCode: valid state, no code → 400 (REQ-37).
func TestCallbackMissingCode(t *testing.T) {
	tsv, _, state := callbackSetup(t)

	rec := tsv.do(t, "GET", "/login/callback?state="+state.Value, "", state)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	assertNoSession(t, rec)
	tsv.checkAudit(t, 0)
}

// TestCallbackExchangeFailed: a failed token exchange → 400, no session,
// no audit.
func TestCallbackExchangeFailed(t *testing.T) {
	tsv, em, state := callbackSetup(t)
	em.oauthError = "bad_verification_code"

	rec := tsv.do(t, "GET", "/login/callback?code=abc&state="+state.Value, "", state)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	assertNoSession(t, rec)
	tsv.checkAudit(t, 0)
}

// TestCallbackTokenRevoked: a 401 on verify → the friendly 200
// session-expired page, no session, no audit (REQ-38).
func TestCallbackTokenRevoked(t *testing.T) {
	tsv, em, state := callbackSetup(t)
	em.userStatus = 401

	rec := tsv.do(t, "GET", "/login/callback?code=abc&state="+url.QueryEscape(state.Value), "", state)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "Your GitHub session expired. Please sign in again.") {
		t.Error("pinned session-expired message missing")
	}
	assertNoSession(t, rec)
	tsv.checkAudit(t, 0)
}

// TestCallbackSuccess: the happy path — session sealed (8 h TTL, A-42),
// state cleared, 302 to the form, no audit.
func TestCallbackSuccess(t *testing.T) {
	tsv, em, state := callbackSetup(t)
	em.userLogin = "alice"
	em.userID = 42

	rec := tsv.do(t, "GET", "/login/callback?code=abc&state="+url.QueryEscape(state.Value), "", state)

	if rec.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != "/" {
		t.Errorf("Location = %q, want /", loc)
	}
	sess, ok := cookieFromResponse(t, rec, session.SessionCookieName)
	if !ok {
		t.Fatal("no session cookie on success")
	}
	if sess.Path != "/" || !sess.HttpOnly || !sess.Secure || sess.SameSite != http.SameSiteLaxMode {
		t.Errorf("session cookie attrs = %+v, want A-42 flags", sess)
	}
	assertStateCleared(t, rec)
	checkHeaders(t, rec)
	tsv.checkAudit(t, 0)

	// The sealed session decrypts to the verified identity.
	loaded, err := session.Deserialize(sess.Value, tsv.key)
	if err != nil {
		t.Fatalf("session round-trip: %v", err)
	}
	if loaded.Login != "alice" || loaded.UserID != 42 || loaded.CSRF == "" {
		t.Errorf("session = %+v, want alice/42 with a CSRF token", loaded)
	}
}

// assertStateCleared asserts the state cookie is expired on the way out
// (A-21: cleared on the callback).
func assertStateCleared(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	raw := rec.Header().Get("Set-Cookie")
	for _, line := range strings.Split(raw, "\n") {
		if strings.Contains(line, session.StateCookieName) && !strings.Contains(line, "Max-Age=0") {
			t.Errorf("state cookie not cleared: %q", line)
		}
	}
}
