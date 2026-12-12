// Copyright 2026 The autopen Authors
// SPDX-License-Identifier: Apache-2.0

package githubapp

import (
	"strings"
	"testing"
)

func TestAppSlug(t *testing.T) {
	keyPEM, pub := testAppKey(t)
	f := newFakeGitHub(t, pub)
	c := newTestClient(t, f, keyPEM)

	slug, err := c.AppSlug(testCtx())
	if err != nil {
		t.Fatalf("AppSlug: %v", err)
	}
	if slug != "autopen-fake" {
		t.Errorf("slug = %q, want autopen-fake", slug)
	}
	reqs := f.requests("/app")
	if len(reqs) != 1 {
		t.Fatalf("/app calls = %d, want 1", len(reqs))
	}
	if strings.Count(reqs[0].auth, ".") != 2 {
		t.Errorf("auth = %q, want the App JWT (three segments)", reqs[0].auth)
	}
}

// TestAppSlugNotCached pins the REQ-22 state whitelist: a second call hits
// the API again (A-44's "cached" reading is overridden by the invariant).
func TestAppSlugNotCached(t *testing.T) {
	keyPEM, pub := testAppKey(t)
	f := newFakeGitHub(t, pub)
	c := newTestClient(t, f, keyPEM)

	if _, err := c.AppSlug(testCtx()); err != nil {
		t.Fatalf("AppSlug: %v", err)
	}
	if _, err := c.AppSlug(testCtx()); err != nil {
		t.Fatalf("AppSlug (2nd): %v", err)
	}
	if got := len(f.requests("/app")); got != 2 {
		t.Errorf("/app calls = %d, want 2 (no third cache is permitted, REQ-22)", got)
	}
}

// TestAppSlugAuthFailure: a JWT failure on GET /app surfaces as APIError.
func TestAppSlugAuthFailure(t *testing.T) {
	// A client whose key does not match the fake's public key.
	_, pub := testAppKey(t)
	otherPEM, _ := testAppKey(t)
	f := newFakeGitHub(t, pub)
	c := newTestClient(t, f, otherPEM)

	if _, err := c.AppSlug(testCtx()); err == nil {
		t.Fatal("AppSlug with a foreign key: got success, want a 401 APIError")
	}
}
