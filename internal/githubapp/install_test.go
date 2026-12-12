// Copyright 2026 The autopen Authors
// SPDX-License-Identifier: Apache-2.0

package githubapp

import (
	"errors"
	"net/http"
	"testing"
	"time"
)

func TestInstallationTokenCaches(t *testing.T) {
	keyPEM, pub := testAppKey(t)
	f := newFakeGitHub(t, pub)
	c := newTestClient(t, f, keyPEM)

	tok1, err := c.InstallationToken(testCtx(), 191724994)
	if err != nil {
		t.Fatalf("InstallationToken: %v", err)
	}
	tok2, err := c.InstallationToken(testCtx(), 191724994)
	if err != nil {
		t.Fatalf("InstallationToken (2nd): %v", err)
	}
	if tok1 != tok2 {
		t.Errorf("tokens differ across calls within the 55-min window: %q vs %q", tok1, tok2)
	}
	if got := f.mintCount(); got != 1 {
		t.Errorf("mints = %d, want 1 (cache hit on the second call)", got)
	}
	if tok1 != "ghs_test_1" {
		t.Errorf("token = %q, want ghs_test_1", tok1)
	}
}

// TestInstallationTokenRefreshes: an entry older than the 55-min TTL is
// re-minted (white-box: the tests live in this package and age the cache
// entry directly — no production hook).
func TestInstallationTokenRefreshes(t *testing.T) {
	keyPEM, pub := testAppKey(t)
	f := newFakeGitHub(t, pub)
	c := newTestClient(t, f, keyPEM)

	if _, err := c.InstallationToken(testCtx(), 191724994); err != nil {
		t.Fatalf("InstallationToken: %v", err)
	}
	c.mu.Lock()
	c.installTokens[191724994] = tokenEntry{token: "ghs_test_1", issuedAt: time.Now().Add(-56 * time.Minute)}
	c.mu.Unlock()

	tok, err := c.InstallationToken(testCtx(), 191724994)
	if err != nil {
		t.Fatalf("InstallationToken (stale): %v", err)
	}
	if tok != "ghs_test_2" {
		t.Errorf("token = %q, want ghs_test_2 (a fresh mint)", tok)
	}
	if got := f.mintCount(); got != 2 {
		t.Errorf("mints = %d, want 2", got)
	}
}

func TestInstallationTokenRejectsNonPositiveID(t *testing.T) {
	keyPEM, pub := testAppKey(t)
	f := newFakeGitHub(t, pub)
	c := newTestClient(t, f, keyPEM)
	if _, err := c.InstallationToken(testCtx(), 0); err == nil {
		t.Error("InstallationToken(0): got success, want error")
	}
}

func TestInstallationIDFound(t *testing.T) {
	keyPEM, pub := testAppKey(t)
	f := newFakeGitHub(t, pub)
	c := newTestClient(t, f, keyPEM)

	id, found, err := c.InstallationID(testCtx(), "gigawhat", "repo")
	if err != nil {
		t.Fatalf("InstallationID: %v", err)
	}
	if !found || id != 191724994 {
		t.Errorf("got (%d, %v), want (191724994, true)", id, found)
	}
	// REQ-25: the lookup rides the App JWT, never an installation token.
	reqs := f.requests("/repos/gigawhat/repo/installation")
	if len(reqs) != 1 || !stringsPrefixJWT(reqs[0].auth) {
		t.Errorf("installation auth = %+v, want an App JWT", reqs)
	}
}

func TestInstallationIDNotFound(t *testing.T) {
	keyPEM, pub := testAppKey(t)
	f := newFakeGitHub(t, pub)
	f.set(func(k *fakeKnobs) { k.installStatus = http.StatusNotFound })
	c := newTestClient(t, f, keyPEM)

	id, found, err := c.InstallationID(testCtx(), "gigawhat", "repo")
	if err != nil {
		t.Fatalf("InstallationID on 404: err = %v, want nil (REQ-26: no leakage)", err)
	}
	if found || id != 0 {
		t.Errorf("got (%d, %v), want (0, false) — a 404 is indistinguishable from a missing repo", id, found)
	}
}

// TestInstallationIDNull: a 200 with a null id (the not-installed shape the
// REST endpoint can return) maps to found=false, err=nil — the same
// no-leakage contract as the 404 (REQ-26/A-3).
func TestInstallationIDNull(t *testing.T) {
	keyPEM, pub := testAppKey(t)
	f := newFakeGitHub(t, pub)
	f.set(func(k *fakeKnobs) { k.installNull = true })
	c := newTestClient(t, f, keyPEM)

	id, found, err := c.InstallationID(testCtx(), "gigawhat", "repo")
	if err != nil {
		t.Fatalf("InstallationID on a null id: err = %v, want nil", err)
	}
	if found || id != 0 {
		t.Errorf("got (%d, %v), want (0, false)", id, found)
	}
}

func TestInstallationIDAPIError(t *testing.T) {
	keyPEM, pub := testAppKey(t)
	f := newFakeGitHub(t, pub)
	f.set(func(k *fakeKnobs) { k.installStatus = http.StatusInternalServerError })
	c := newTestClient(t, f, keyPEM)

	_, found, err := c.InstallationID(testCtx(), "gigawhat", "repo")
	var a *APIError
	if !errors.As(err, &a) || a.Status != http.StatusInternalServerError {
		t.Fatalf("err = %v, want APIError 500", err)
	}
	if found {
		t.Error("found = true on API error, want false")
	}
}

func stringsPrefixJWT(s string) bool {
	parts := split3(s)
	return len(parts) == 3
}

func split3(s string) []string {
	out := make([]string, 0, 3)
	start := 0
	for i, r := range s {
		if r == '.' {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	out = append(out, s[start:])
	return out
}
