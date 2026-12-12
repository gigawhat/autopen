// Copyright 2026 The autopen Authors
// SPDX-License-Identifier: Apache-2.0

package githubapp

import (
	"strconv"
	"testing"
	"time"
)

func TestVerifyUserCacheKeyIsHashed(t *testing.T) {
	keyPEM, pub := testAppKey(t)
	f := newFakeGitHub(t, pub)
	f.set(func(k *fakeKnobs) { k.userOK = true })
	c := newTestClient(t, f, keyPEM)

	tok := "user-token-123"
	if _, err := c.VerifyUser(testCtx(), tok); err != nil {
		t.Fatalf("VerifyUser: %v", err)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.userVerifies[tok]; ok {
		t.Error("cache keyed by the raw token — must be keyed by SHA-256 (A-25)")
	}
	entry, ok := c.userVerifies[sha256Hex(tok)]
	if !ok {
		t.Fatalf("no entry under the SHA-256 key %s", sha256Hex(tok))
	}
	if entry.user.Login != "alice" {
		t.Errorf("cached user = %+v, want alice", entry.user)
	}
}

// TestVerifyUserCacheEviction: entries past the 60 s TTL are swept when the
// map passes the threshold, so one entry per distinct token never grows the
// map unbounded (A-25).
func TestVerifyUserCacheEviction(t *testing.T) {
	keyPEM, pub := testAppKey(t)
	f := newFakeGitHub(t, pub)
	f.set(func(k *fakeKnobs) { k.userOK = true })
	c := newTestClient(t, f, keyPEM)

	for i := 0; i < 200; i++ {
		if _, err := c.VerifyUser(testCtx(), "token-"+strconv.Itoa(i)); err != nil {
			t.Fatalf("VerifyUser %d: %v", i, err)
		}
	}
	// Age every entry past the TTL, then trigger the sweep with a store.
	c.mu.Lock()
	for k, e := range c.userVerifies {
		e.verifiedAt = time.Now().Add(-2 * verifyTTL)
		c.userVerifies[k] = e
	}
	c.mu.Unlock()
	if _, err := c.VerifyUser(testCtx(), "token-fresh"); err != nil {
		t.Fatalf("VerifyUser (post-sweep): %v", err)
	}
	c.mu.Lock()
	if _, ok := c.userVerifies[sha256Hex("token-0")]; ok {
		t.Error("stale entries survived the sweep")
	}
	if _, ok := c.userVerifies[sha256Hex("token-fresh")]; !ok {
		t.Error("the fresh entry was dropped along with the stale ones")
	}
	c.mu.Unlock()
}
