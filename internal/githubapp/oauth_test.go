// Copyright 2026 The autopen Authors
// SPDX-License-Identifier: Apache-2.0

package githubapp

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestExchangeCodeSuccessForm(t *testing.T) {
	keyPEM, pub := testAppKey(t)
	f := newFakeGitHub(t, pub)
	c := newTestClient(t, f, keyPEM)

	tok, err := c.ExchangeCode(testCtx(), "good-code")
	if err != nil {
		t.Fatalf("ExchangeCode: %v", err)
	}
	if tok != "user-token-123" {
		t.Errorf("token = %q, want user-token-123", tok)
	}
	reqs := f.requests("/login/oauth/access_token")
	if len(reqs) != 1 {
		t.Fatalf("token calls = %d, want 1", len(reqs))
	}
	// The spike-pinned contract: client credentials in the form body, plus
	// redirect_uri matching the registered callback; never in the URL.
	kv, err := url.ParseQuery(reqs[0].body)
	if err != nil {
		t.Fatalf("form body is not url-encoded: %v (body: %s)", err, reqs[0].body)
	}
	if kv.Get("client_id") != "test-client-id" || kv.Get("client_secret") != "test-client-secret" {
		t.Errorf("client credentials = %q/%q (body: %s)", kv.Get("client_id"), kv.Get("client_secret"), reqs[0].body)
	}
	if kv.Get("code") != "good-code" {
		t.Errorf("code = %q, want good-code", kv.Get("code"))
	}
	wantRedirect := "http://" + hostOf(f) + "/login/callback"
	if kv.Get("redirect_uri") != wantRedirect {
		t.Errorf("redirect_uri = %q, want %q (the App-registered callback)", kv.Get("redirect_uri"), wantRedirect)
	}
}

func TestExchangeCodeSuccessJSON(t *testing.T) {
	keyPEM, pub := testAppKey(t)
	f := newFakeGitHub(t, pub)
	c := newTestClient(t, f, keyPEM)

	tok, err := c.ExchangeCode(testCtx(), "good-code-json")
	if err != nil {
		t.Fatalf("ExchangeCode: %v", err)
	}
	if tok != "user-token-json" {
		t.Errorf("token = %q, want user-token-json", tok)
	}
}

func TestExchangeCodeError(t *testing.T) {
	keyPEM, pub := testAppKey(t)
	f := newFakeGitHub(t, pub)
	c := newTestClient(t, f, keyPEM)

	// A code without the registered redirect_uri → the token endpoint's
	// error form (spike A-1: the mismatch is enforced).
	_, err := c.ExchangeCode(testCtx(), "garbage-code")
	if err == nil {
		t.Fatal("ExchangeCode with a bad code: got success, want error")
	}
	var a *APIError
	if !errors.As(err, &a) {
		t.Fatalf("err = %T (%v), want *APIError", err, err)
	}
	if a.Status != http.StatusBadRequest {
		t.Errorf("Status = %d, want 400 (OAuth error riding 200)", a.Status)
	}
	if !strings.Contains(a.Msg, "redirect_uri_mismatch") {
		t.Errorf("Msg = %q, want the OAuth error name", a.Msg)
	}
}

// TestVerifyUser covers the REQ-7 re-verification + the A-25 60 s cache:
// one GET /user per token within the TTL, 401 → ErrTokenInvalid without
// caching the failure.
func TestVerifyUser(t *testing.T) {
	keyPEM, pub := testAppKey(t)
	f := newFakeGitHub(t, pub)
	f.set(func(k *fakeKnobs) { k.userOK = true })
	c := newTestClient(t, f, keyPEM)

	u, err := c.VerifyUser(testCtx(), "user-token-123")
	if err != nil {
		t.Fatalf("VerifyUser: %v", err)
	}
	if u.Login != "alice" || u.ID != 1001 {
		t.Errorf("user = %+v, want alice/1001", u)
	}
	// Same token within the TTL: served from cache, no second GET /user.
	if _, err := c.VerifyUser(testCtx(), "user-token-123"); err != nil {
		t.Fatalf("VerifyUser (cached): %v", err)
	}
	// A different token: a fresh GET /user.
	if _, err := c.VerifyUser(testCtx(), "user-token-456"); err != nil {
		t.Fatalf("VerifyUser (second token): %v", err)
	}
	if got := f.userHitCount(); got != 2 {
		t.Errorf("GET /user hits = %d, want 2 (one per distinct token)", got)
	}
	// The user token must ride the request.
	reqs := f.requests("/user")
	if len(reqs) != 2 || reqs[0].auth != "user-token-123" || reqs[1].auth != "user-token-456" {
		t.Errorf("GET /user auths = %+v, want the raw user tokens", reqs)
	}
}

func TestVerifyUser401(t *testing.T) {
	keyPEM, pub := testAppKey(t)
	f := newFakeGitHub(t, pub)
	f.set(func(k *fakeKnobs) { k.userOK = false })
	c := newTestClient(t, f, keyPEM)

	_, err := c.VerifyUser(testCtx(), "user-token-123")
	if !errors.Is(err, ErrTokenInvalid) {
		t.Fatalf("err = %v, want ErrTokenInvalid", err)
	}
	if _, err := c.VerifyUser(testCtx(), "user-token-123"); !errors.Is(err, ErrTokenInvalid) {
		t.Fatalf("retry err = %v, want ErrTokenInvalid (no negative cache)", err)
	}
	if got := f.userHitCount(); got != 2 {
		t.Errorf("GET /user hits = %d, want 2 (failures are not cached)", got)
	}
}

func hostOf(f *fakeGitHub) string {
	u := f.srv.URL
	u = strings.TrimPrefix(u, "http://")
	return u
}
