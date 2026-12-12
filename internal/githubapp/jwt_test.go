// Copyright 2026 The autopen Authors
// SPDX-License-Identifier: Apache-2.0

package githubapp

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"forgejo.tailf3731.ts.net/gigawhat/autopen/internal/config"
)

// TestAppJWT verifies the pinned JWT shape: RS256 header, iss = App ID, a
// 10-minute validity window (exp - iat = 600), and a signature the fake can
// verify.
func TestAppJWT(t *testing.T) {
	keyPEM, pub := testAppKey(t)
	f := newFakeGitHub(t, pub)
	c := newTestClient(t, f, keyPEM)

	tok, err := c.AppJWT()
	if err != nil {
		t.Fatalf("AppJWT: %v", err)
	}
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		t.Fatalf("JWT has %d segments, want 3", len(parts))
	}
	var hdr struct {
		Alg string `json:"alg"`
		Typ string `json:"typ"`
	}
	mustJSON(t, decodeB64(t, parts[0]), &hdr)
	if hdr.Alg != "RS256" || hdr.Typ != "JWT" {
		t.Fatalf("JWT header = %+v, want RS256/JWT", hdr)
	}
	var claims struct {
		Iss json.Number `json:"iss"`
		Iat int64       `json:"iat"`
		Exp int64       `json:"exp"`
	}
	mustJSON(t, decodeB64(t, parts[1]), &claims)
	if claims.Iss.String() != "6169938" {
		t.Errorf("iss = %s, want 6169938", claims.Iss)
	}
	if d := claims.Exp - claims.Iat; d != 600 {
		t.Errorf("exp - iat = %d s, want 600 (10-minute window)", d)
	}
	now := time.Now().Unix()
	if claims.Iat > now || claims.Exp <= now {
		t.Errorf("claims iat=%d exp=%d now=%d: validity window invalid", claims.Iat, claims.Exp, now)
	}
	sig := decodeB64(t, parts[2])
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(pub, crypto.SHA256, digest[:], sig); err != nil {
		t.Errorf("signature invalid: %v", err)
	}
}

// TestAppJWTWithoutKey: a config with no parseable key makes AppJWT fail
// (New itself succeeds — key failures surface at call time).
func TestAppJWTWithoutKey(t *testing.T) {
	c := New(config.Config{GitHubAppID: 6169938, GitHubAPIBase: "https://api.github.com"})
	if _, err := c.AppJWT(); err == nil {
		t.Error("AppJWT with no key: got success, want error")
	}
}

// TestAPIErrorMetadata verifies the error surfacing contract: status,
// X-GitHub-Request-Id, and Retry-After all land in APIError.
func TestAPIErrorMetadata(t *testing.T) {
	keyPEM, pub := testAppKey(t)
	f := newFakeGitHub(t, pub)
	f.set(func(k *fakeKnobs) {
		k.prStatus = http.StatusTooManyRequests
		k.retryAfter = "45"
	})
	c := newTestClient(t, f, keyPEM)

	_, err := c.FetchPR(testCtx(), "gigawhat", "repo", 7)
	var a *APIError
	if !errors.As(err, &a) {
		t.Fatalf("err = %T (%v), want *APIError", err, err)
	}
	if a.Status != http.StatusTooManyRequests {
		t.Errorf("Status = %d, want 429", a.Status)
	}
	if a.RequestID != "FAKE-REQ-1" {
		t.Errorf("RequestID = %q, want FAKE-REQ-1", a.RequestID)
	}
	if a.RetryAfter != 45*time.Second {
		t.Errorf("RetryAfter = %v, want 45s", a.RetryAfter)
	}
}

// TestTransportFailureMapsTo500: no response received → APIError{500}.
func TestTransportFailureMapsTo500(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	deadURL := "http://" + ln.Addr().String()
	_ = ln.Close()

	// The client's key must still parse; only the base URL is dead.
	keyPEM2, _ := testAppKey(t)
	c := New(config.Config{
		GitHubAppID:         6169938,
		GitHubAppPrivateKey: keyPEM2,
		GitHubAPIBase:       deadURL,
		GitHubGraphQLURL:    deadURL + "/graphql",
	})

	_, err = c.FetchPR(testCtx(), "gigawhat", "repo", 7)
	var a *APIError
	if !errors.As(err, &a) {
		t.Fatalf("err = %T (%v), want *APIError", err, err)
	}
	if a.Status != http.StatusInternalServerError {
		t.Errorf("Status = %d, want 500", a.Status)
	}
}

// TestContextDeadlineSurfacesAsIs: a deadlined request returns the context
// error, not APIError (C8 maps it to the pinned timeout outcome, A-18).
func TestContextDeadlineSurfacesAsIs(t *testing.T) {
	keyPEM, pub := testAppKey(t)
	f := newFakeGitHub(t, pub)
	f.set(func(k *fakeKnobs) { k.slow = 500 * time.Millisecond })
	c := newTestClient(t, f, keyPEM)

	ctx, cancel := context.WithTimeout(testCtx(), 50*time.Millisecond)
	defer cancel()
	_, err := c.FetchPR(ctx, "gigawhat", "repo", 7)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want context.DeadlineExceeded", err)
	}
}

// TestTokenRefreshOn401 verifies the pinned failure mapping: a 401 from an
// installation-token call invalidates the cached token, re-mints, retries
// once, and succeeds.
func TestTokenRefreshOn401(t *testing.T) {
	keyPEM, pub := testAppKey(t)
	f := newFakeGitHub(t, pub)
	f.set(func(k *fakeKnobs) { k.prRejectToken = "ghs_test_1" })
	c := newTestClient(t, f, keyPEM)

	pr, err := c.FetchPR(testCtx(), "gigawhat", "repo", 7)
	if err != nil {
		t.Fatalf("FetchPR: %v", err)
	}
	if pr.Number != 7 {
		t.Errorf("Number = %d, want 7", pr.Number)
	}
	if got := f.mintCount(); got != 2 {
		t.Errorf("mints = %d, want 2 (original + refresh)", got)
	}
	prReqs := f.requests("/repos/gigawhat/repo/pulls/7")
	if len(prReqs) != 2 {
		t.Fatalf("PR calls = %d, want 2 (original + retry)", len(prReqs))
	}
	if prReqs[1].auth != "ghs_test_2" {
		t.Errorf("retry auth = %q, want ghs_test_2", prReqs[1].auth)
	}
}

// TestTokenStill401Surfaces: a token rejected on every attempt surfaces as
// APIError{401} after exactly one refresh + retry.
func TestTokenStill401Surfaces(t *testing.T) {
	keyPEM, pub := testAppKey(t)
	f := newFakeGitHub(t, pub)
	f.set(func(k *fakeKnobs) { k.prRejectToken = "ALL" })
	c := newTestClient(t, f, keyPEM)

	_, err := c.FetchPR(testCtx(), "gigawhat", "repo", 7)
	var a *APIError
	if !errors.As(err, &a) || a.Status != http.StatusUnauthorized {
		t.Fatalf("err = %v, want APIError 401", err)
	}
	if got := f.mintCount(); got != 2 {
		t.Errorf("mints = %d, want 2 (one refresh)", got)
	}
	if got := len(f.requests("/repos/gigawhat/repo/pulls/7")); got != 2 {
		t.Errorf("PR calls = %d, want 2 (one retry)", got)
	}
}
