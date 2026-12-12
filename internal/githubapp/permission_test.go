// Copyright 2026 The autopen Authors
// SPDX-License-Identifier: Apache-2.0

package githubapp

import (
	"errors"
	"strings"
	"testing"

	"forgejo.tailf3731.ts.net/gigawhat/autopen/internal/config"
)

func TestCheckWriteAccessFound(t *testing.T) {
	keyPEM, pub := testAppKey(t)
	f := newFakeGitHub(t, pub)
	f.set(func(k *fakeKnobs) { k.graphqlMode = "hit" })
	c := newTestClient(t, f, keyPEM)

	raw, found, err := c.CheckWriteAccess(testCtx(), "gigawhat", "repo", "alice", config.Affiliation("direct"))
	if err != nil {
		t.Fatalf("CheckWriteAccess: %v", err)
	}
	if !found {
		t.Fatal("found = false, want true (login-filtered hit)")
	}
	if raw != "write" {
		t.Errorf("rawLevel = %q, want \"write\" (GitHub enum lowercased)", raw)
	}
	if got := f.graphqlCallCount(); got != 1 {
		t.Errorf("graphql calls = %d, want 1 (login-filtered, single page)", got)
	}
}

func TestCheckWriteAccessMiss(t *testing.T) {
	keyPEM, pub := testAppKey(t)
	f := newFakeGitHub(t, pub)
	f.set(func(k *fakeKnobs) { k.graphqlMode = "miss" })
	c := newTestClient(t, f, keyPEM)

	raw, found, err := c.CheckWriteAccess(testCtx(), "gigawhat", "repo", "alice", config.Affiliation("direct"))
	if err != nil {
		t.Fatalf("CheckWriteAccess: %v", err)
	}
	if found || raw != "" {
		t.Errorf("got (%q, %v), want (\"\", false) for an absent requester", raw, found)
	}
}

func TestCheckWriteAccessRepoNotVisible(t *testing.T) {
	keyPEM, pub := testAppKey(t)
	f := newFakeGitHub(t, pub)
	f.set(func(k *fakeKnobs) { k.graphqlMode = "null" })
	c := newTestClient(t, f, keyPEM)

	raw, found, err := c.CheckWriteAccess(testCtx(), "gigawhat", "repo", "alice", config.Affiliation("direct"))
	if err != nil {
		t.Fatalf("CheckWriteAccess on a null repository: err = %v, want nil", err)
	}
	if found || raw != "" {
		t.Errorf("got (%q, %v), want (\"\", false)", raw, found)
	}
}

// TestCheckWriteAccessTruncated: hasNextPage never settling → the A-12 cap
// fails closed after exactly 10 pages of 100.
func TestCheckWriteAccessTruncated(t *testing.T) {
	keyPEM, pub := testAppKey(t)
	f := newFakeGitHub(t, pub)
	f.set(func(k *fakeKnobs) { k.graphqlMode = "truncated" })
	c := newTestClient(t, f, keyPEM)

	_, _, err := c.CheckWriteAccess(testCtx(), "gigawhat", "repo", "alice", config.Affiliation("direct"))
	if !errors.Is(err, ErrLookupTruncated) {
		t.Fatalf("err = %v, want ErrLookupTruncated", err)
	}
	if got := f.graphqlCallCount(); got != lookupPageCap {
		t.Errorf("graphql calls = %d, want %d (the A-12 cap)", got, lookupPageCap)
	}
}

// TestCheckWriteAccessQueryShape pins the spike-A-4 query: the
// login-filtered collaborators connection with the four arguments, and the
// installation token as the credential.
func TestCheckWriteAccessQueryShape(t *testing.T) {
	keyPEM, pub := testAppKey(t)
	f := newFakeGitHub(t, pub)
	f.set(func(k *fakeKnobs) { k.graphqlMode = "hit" })
	c := newTestClient(t, f, keyPEM)

	if _, _, err := c.CheckWriteAccess(testCtx(), "gigawhat", "repo", "alice", config.Affiliation("all")); err != nil {
		t.Fatalf("CheckWriteAccess: %v", err)
	}
	reqs := f.requests("/graphql")
	if len(reqs) != 1 {
		t.Fatalf("graphql calls = %d, want 1", len(reqs))
	}
	q := graphqlQueryText(reqs[0].body)
	for _, want := range []string{
		"repository(owner: $owner, name: $name)",
		"collaborators(affiliation: $affiliation, login: $login, first: $first, after: $after)",
		"hasNextPage",
		"endCursor",
		"permission",
	} {
		if !strings.Contains(q, want) {
			t.Errorf("query missing %q (query: %s)", want, q)
		}
	}
	vars := graphqlVars(reqs[0].body)
	if vars["owner"] != "gigawhat" || vars["name"] != "repo" || vars["login"] != "alice" {
		t.Errorf("variables = %v, want owner/name/login passed through", vars)
	}
	if vars["affiliation"] != "ALL" {
		t.Errorf("affiliation = %v, want ALL (config value mapped to the enum)", vars["affiliation"])
	}
	if vars["first"] != float64(100) {
		t.Errorf("first = %v, want 100", vars["first"])
	}
	if vars["after"] != nil {
		t.Errorf("after = %v, want nil on the first page", vars["after"])
	}
	if !strings.HasPrefix(reqs[0].auth, "ghs_test_") {
		t.Errorf("auth = %q, want the installation token", reqs[0].auth)
	}
}

func TestCheckWriteAccessGraphQLError(t *testing.T) {
	keyPEM, pub := testAppKey(t)
	f := newFakeGitHub(t, pub)
	f.set(func(k *fakeKnobs) { k.graphqlMode = "err200" })
	c := newTestClient(t, f, keyPEM)

	_, _, err := c.CheckWriteAccess(testCtx(), "gigawhat", "repo", "alice", config.Affiliation("direct"))
	var a *APIError
	if !errors.As(err, &a) {
		t.Fatalf("err = %T (%v), want *APIError", err, err)
	}
	// A 200-with-GraphQL-errors has no HTTP status to report; the mapping
	// uses 400 so the value stays in APIError's 4xx/5xx domain.
	if a.Status != 400 {
		t.Errorf("Status = %d, want 400", a.Status)
	}
	if !strings.Contains(a.Msg, "doesn't exist") {
		t.Errorf("Msg = %q, want the GraphQL error message", a.Msg)
	}
}
