// Copyright 2026 The autopen Authors
// SPDX-License-Identifier: Apache-2.0

package ratelimit

import (
	"context"
	"sync"
	"testing"
	"time"

	"golang.org/x/time/rate"
)

// fakeClock drives the limiter's injected time source so the windows behave
// deterministically and instantly; production runs on time.Now.
type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time          { return c.t }
func (c *fakeClock) advance(d time.Duration) { c.t = c.t.Add(d) }

func newTestLimiter(userPerHour, repoPerHour int) (*Limiter, *fakeClock) {
	clk := &fakeClock{t: time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)}
	l := New(userPerHour, repoPerHour)
	l.now = clk.now
	return l, clk
}

// The windows must match the pinned contract values (A-13/A-15).
func TestNewPinnedWindows(t *testing.T) {
	l := New(5, 20)
	if l.userRate != rate.Limit(5.0/3600) || l.userBurst != 5 {
		t.Errorf("user window = (%v, %d), want (5/h, burst 5)", l.userRate, l.userBurst)
	}
	if l.repoRate != rate.Limit(20.0/3600) || l.repoBurst != 20 {
		t.Errorf("repo window = (%v, %d), want (20/h, burst 20)", l.repoRate, l.repoBurst)
	}
	if l.httpRate != rate.Limit(1.0/6.0) || l.httpBurst != 5 {
		t.Errorf("http window = (%v, %d), want (1/6s, burst 5)", l.httpRate, l.httpBurst)
	}
}

// A check must never spend the token a later approval consumes (A-13).
func TestCheckDoesNotConsume(t *testing.T) {
	l, _ := newTestLimiter(1, 1) // 1 token/h, burst 1

	if ok, _ := l.CheckUser(1); !ok {
		t.Fatal("CheckUser on a fresh window = false, want true")
	}
	if ok, _ := l.CheckUser(1); !ok { // a consuming check would empty the burst-1 bucket here
		t.Fatal("second CheckUser = false, want true (check must not consume)")
	}
	if ok, _ := l.CheckRepo("acme/payments"); !ok {
		t.Fatal("CheckRepo on a fresh window = false, want true")
	}
	if ok, _ := l.CheckRepo("acme/payments"); !ok {
		t.Fatal("second CheckRepo = false, want true (check must not consume)")
	}
}

// Check vs consume: a taken token is gone until it refills, and retryAfter is
// the refill wait rounded up to whole seconds (A-13). 225/h is 1 token per
// 16 s — an exact power-of-two rate, so the refill boundaries are exact.
func TestConsumeAndRetryAfter(t *testing.T) {
	l, clk := newTestLimiter(225, 225)

	for i := 0; i < 225; i++ {
		if !l.ConsumeUser(1) {
			t.Fatalf("ConsumeUser %d = false, want true (burst 225)", i+1)
		}
	}
	if l.ConsumeUser(1) {
		t.Fatal("ConsumeUser with no token = true, want false (no time passed)")
	}

	ok, ra := l.CheckUser(1) // 1 token missing at 1/16s: exactly 16.0 s
	if ok || ra != 16*time.Second {
		t.Fatalf("CheckUser after a full take = (%v, %v), want (false, 16s)", ok, ra)
	}

	clk.advance(8 * time.Second) // 0.5 token: exact half, rounds up to 8 s
	if _, ra = l.CheckUser(1); ra != 8*time.Second {
		t.Fatalf("retryAfter at 0.5 token = %v, want 8s", ra)
	}
	clk.advance(8 * time.Second) // 1.0 token: exact full refill
	if ok, ra = l.CheckUser(1); !ok || ra != 0 {
		t.Fatalf("CheckUser after a full refill = (%v, %v), want (true, 0)", ok, ra)
	}
}

// The reservation delay at the production default rates (A-13).
func TestRetryAfterAtDefaultRates(t *testing.T) {
	l, _ := newTestLimiter(5, 20)
	for i := 0; i < 5; i++ {
		if !l.ConsumeUser(1) {
			t.Fatalf("ConsumeUser %d = false, want true (burst 5)", i+1)
		}
	}
	if _, ra := l.CheckUser(1); ra != 720*time.Second { // 1 token at 5/h = 12 min
		t.Fatalf("user retryAfter = %v, want 720s", ra)
	}
	for i := 0; i < 20; i++ {
		if !l.ConsumeRepo("acme/payments") {
			t.Fatalf("ConsumeRepo %d = false, want true (burst 20)", i+1)
		}
	}
	if _, ra := l.CheckRepo("acme/payments"); ra != 180*time.Second { // 1 token at 20/h = 3 min
		t.Fatalf("repo retryAfter = %v, want 180s", ra)
	}
}

// A-15: burst 5, then 1 request per 6 s; a denied request must not mutate the
// window (a failed AllowN consumes nothing).
func TestHTTPWindow(t *testing.T) {
	l, clk := newTestLimiter(5, 20)

	for i := 0; i < 5; i++ {
		clk.advance(time.Microsecond)
		if ok, ra := l.HTTPCheck(7); !ok || ra != 0 {
			t.Fatalf("HTTPCheck %d within the burst = (%v, %v), want (true, 0)", i+1, ok, ra)
		}
	}
	ok, ra := l.HTTPCheck(7) // burst exhausted
	if ok {
		t.Fatal("HTTPCheck beyond the burst = true, want false")
	}
	if ra < 5*time.Second || ra > 6*time.Second {
		t.Fatalf("retryAfter = %v, want in (5s, 6s] for a 1/6 s window", ra)
	}

	clk.advance(3 * time.Second) // 0.5 token: the wait is exactly 3 s
	if ok, ra = l.HTTPCheck(7); ok || ra != 3*time.Second {
		t.Fatalf("HTTPCheck at 0.5 token = (%v, %v), want (false, 3s)", ok, ra)
	}
	clk.advance(3 * time.Second) // 1 token
	if ok, ra = l.HTTPCheck(7); !ok || ra != 0 {
		t.Fatalf("HTTPCheck after the 6 s wait = (%v, %v), want (true, 0)", ok, ra)
	}

	for i := 0; i < 3; i++ { // steady state: 1 request per 6 s
		if ok, _ := l.HTTPCheck(7); ok {
			t.Fatalf("steady-state HTTPCheck %d = true, want false", i+1)
		}
		clk.advance(6 * time.Second)
		if ok, _ := l.HTTPCheck(7); !ok {
			t.Fatalf("HTTPCheck after a full 6 s = false, want true")
		}
	}

	// Other users keep their own window.
	if ok, _ := l.HTTPCheck(8); !ok {
		t.Fatal("HTTPCheck for another user = false, want true (separate window)")
	}
}

// The cooldown and HTTP windows are independent dimensions (A-13/A-15).
func TestKeysIndependent(t *testing.T) {
	l, _ := newTestLimiter(3600, 1)

	l.ConsumeUser(1)
	if ok, _ := l.CheckUser(2); !ok {
		t.Fatal("user 2 window affected by user 1's take, want independent")
	}
	if ok, _ := l.CheckRepo("acme/payments"); !ok {
		t.Fatal("repo window affected by a user take, want independent")
	}
	l.ConsumeRepo("acme/payments")
	if ok, _ := l.CheckRepo("acme/billing"); !ok {
		t.Fatal("second repo window affected by the first repo's take, want independent")
	}
	if ok, _ := l.HTTPCheck(1); !ok {
		t.Fatal("HTTP window affected by cooldown takes, want independent")
	}
}

// The repo key is the lowercased owner/repo (A-13/A-43); case is normalized
// inside the limiter so keys cannot fragment.
func TestRepoKeyIsLowercased(t *testing.T) {
	l, _ := newTestLimiter(3600, 1)

	if !l.ConsumeRepo("acme/payments") {
		t.Fatal("ConsumeRepo = false, want true")
	}
	if ok, _ := l.CheckRepo("ACME/Payments"); ok {
		t.Fatal("CheckRepo in another case hit a fresh bucket, want the same window")
	}
}

// Concurrent takes: exactly burst tokens are granted when no time passes, and
// the bucket state stays consistent under -race.
func TestConcurrentConsume(t *testing.T) {
	l, _ := newTestLimiter(5, 5) // user: 5/h, burst 5; the clock never advances

	var wg sync.WaitGroup
	got := make(chan bool, 10)
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got <- l.ConsumeUser(42)
		}()
	}
	wg.Wait()
	close(got)

	taken := 0
	for ok := range got {
		if ok {
			taken++
		}
	}
	if taken != 5 {
		t.Fatalf("tokens taken by 10 concurrent consumers = %d, want 5 (burst 5, no refill)", taken)
	}
}

// A-38: entries idle for more than 2 h are evicted, and re-created buckets
// start at full burst.
func TestIdleEviction(t *testing.T) {
	l, clk := newTestLimiter(5, 20)

	l.CheckUser(1)
	l.CheckRepo("acme/payments")
	l.HTTPCheck(7)

	clk.advance(idleTTL) // exactly 2 h: the rule is strictly greater
	l.evictIdle()
	if len(l.users) != 1 || len(l.repos) != 1 || len(l.http) != 1 {
		t.Fatalf("entries at exactly 2 h idle = (%d, %d, %d), want (1, 1, 1)", len(l.users), len(l.repos), len(l.http))
	}
	clk.advance(time.Microsecond)
	l.evictIdle()
	if len(l.users) != 0 || len(l.repos) != 0 || len(l.http) != 0 {
		t.Fatalf("entries after 2 h + 1 µs idle = (%d, %d, %d), want (0, 0, 0)", len(l.users), len(l.repos), len(l.http))
	}

	// Re-created buckets start at full burst.
	if ok, _ := l.CheckUser(1); !ok {
		t.Fatal("CheckUser after eviction = false, want true (fresh full bucket)")
	}
	if ok, _ := l.CheckRepo("acme/payments"); !ok {
		t.Fatal("CheckRepo after eviction = false, want true (fresh full bucket)")
	}
	if ok, _ := l.HTTPCheck(7); !ok {
		t.Fatal("HTTPCheck after eviction = false, want true (fresh full bucket)")
	}
}

// Any activity — even a denied check — refreshes the eviction clock.
func TestRecentActivitySurvivesSweep(t *testing.T) {
	l, clk := newTestLimiter(1, 1) // repo: 1 token/h, burst 1

	if !l.ConsumeRepo("acme/payments") {
		t.Fatal("ConsumeRepo = false, want true")
	}
	clk.advance(30 * time.Minute) // 0.5 token: the check is denied but is activity
	if ok, _ := l.CheckRepo("acme/payments"); ok {
		t.Fatal("CheckRepo at 30 min on a 1/h window = true, want false (0.5 tokens < 1)")
	}
	clk.advance(89 * time.Minute) // the entry is 2h5m old, but last activity was 1h59m ago
	l.evictIdle()
	if len(l.repos) != 1 {
		t.Fatal("recently-active entry evicted, want kept (idle is measured from the last activity)")
	}
}

// Start exits when the context is canceled.
func TestStartStopsOnCancel(t *testing.T) {
	l, _ := newTestLimiter(5, 20)

	ctx, cancel := context.WithCancel(context.Background())
	l.Start(ctx)
	cancel()
	time.Sleep(10 * time.Millisecond) // let the sweep goroutine exit
}
