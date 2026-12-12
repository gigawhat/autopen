// Copyright 2026 The autopen Authors
// SPDX-License-Identifier: Apache-2.0

// Package ratelimit is autopen's in-memory rate limits (PLAN.md C7, REQ-22 —
// the only in-memory state): per-user and per-repo approval cooldowns, token
// buckets of rate N/h with burst N, checked without consuming and taken only
// at the step-9 approval (A-13), plus the per-user HTTP request limiter of 1
// request per 6 s with burst 5, hard-coded (A-15). Idle buckets are evicted to
// bound memory (A-38). State resets on restart; the single-replica deployment
// (REQ-1) makes that acceptable.
package ratelimit

import (
	"context"
	"math"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// A-38 memory bounds: a 15-minute sweep evicts buckets idle for more than
// 2 h. A bucket idle 2 h has fully refilled (the slowest refill is 1 h), so
// eviction never changes a decision — it only frees the map slot.
const (
	sweepInterval = 15 * time.Minute
	idleTTL       = 2 * time.Hour
)

// Limiter owns three sets of mutex-guarded token buckets: cooldown windows
// keyed by user ID and by lowercased owner/repo (A-13/A-43), and the per-user
// HTTP window (A-15).
type Limiter struct {
	mu sync.Mutex

	userRate  rate.Limit // A-13: tokens per second, N/hour
	userBurst int        // A-13: N
	repoRate  rate.Limit
	repoBurst int
	httpRate  rate.Limit // A-15: 1 request per 6 s, hard-coded
	httpBurst int        // A-15: 5

	users map[int64]*bucket
	repos map[string]*bucket
	http  map[int64]*bucket

	// now is the time source; tests inject a fake clock, since x/time/rate
	// has no time seam of its own.
	now func() time.Time
}

// New builds a limiter whose cooldown windows run at userPerHour and
// repoPerHour approvals per hour with burst = rate (A-13). The caller passes
// config-validated values (>= 1); a zero window degrades to one that never
// refills. The HTTP window is fixed by A-15 and not configurable.
func New(userPerHour, repoPerHour int) *Limiter {
	return &Limiter{
		userRate:  rate.Limit(float64(userPerHour) / 3600),
		userBurst: userPerHour,
		repoRate:  rate.Limit(float64(repoPerHour) / 3600),
		repoBurst: repoPerHour,
		httpRate:  rate.Limit(1.0 / 6.0),
		httpBurst: 5,
		users:     make(map[int64]*bucket),
		repos:     make(map[string]*bucket),
		http:      make(map[int64]*bucket),
		now:       time.Now,
	}
}

// Start runs the background sweep that evicts buckets idle for more than
// idleTTL every sweepInterval (A-38) until ctx is done.
func (l *Limiter) Start(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(sweepInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				l.evictIdle()
			}
		}
	}()
}

// CheckUser reports whether userID may attempt an approval now and, if not,
// the wait until a token refills, rounded up to whole seconds (A-13). It does
// not consume quota: the lifecycle checks both windows at step 8, and only
// step 9 takes tokens (A-13/A-38).
func (l *Limiter) CheckUser(userID int64) (bool, time.Duration) {
	now := l.now()
	return window(l.userBucket(userID, now), l.userRate, now)
}

// CheckRepo is CheckUser for a repo, keyed by the lowercased owner/repo
// (A-13/A-43).
func (l *Limiter) CheckRepo(repo string) (bool, time.Duration) {
	now := l.now()
	return window(l.repoBucket(repo, now), l.repoRate, now)
}

// ConsumeUser takes one cooldown token for userID — the only quota-consuming
// call (A-13: only the step-9 approval consumes). false means a concurrent
// take left no token; the caller must treat the request as COOLDOWN and must
// not approve.
func (l *Limiter) ConsumeUser(userID int64) bool {
	now := l.now()
	return l.userBucket(userID, now).lim.AllowN(now, 1)
}

// ConsumeRepo is ConsumeUser for a repo; see ConsumeUser.
func (l *Limiter) ConsumeRepo(repo string) bool {
	now := l.now()
	return l.repoBucket(repo, now).lim.AllowN(now, 1)
}

// HTTPCheck enforces the A-15 window for an authenticated user: 1 request per
// 6 s with burst 5. Unlike the cooldown checks it consumes on a pass — this is
// the HTTP limiter's only entry point, so the take is what enforces the rate.
// On denial it returns the wait until the next token.
func (l *Limiter) HTTPCheck(userID int64) (bool, time.Duration) {
	now := l.now()
	e := l.httpBucket(userID, now)
	if e.lim.AllowN(now, 1) {
		return true, 0
	}
	// A failed AllowN mutates nothing, so the peek matches the denial.
	return false, ceilSeconds(refill(l.httpRate, e.lim.TokensAt(now)))
}

// window peeks a cooldown bucket without consuming (A-38). TokensAt(now) is
// the library's Tokens() evaluated at the injected clock.
func window(e *bucket, r rate.Limit, now time.Time) (bool, time.Duration) {
	tokens := e.lim.TokensAt(now)
	if tokens >= 1 {
		return true, 0
	}
	return false, ceilSeconds(refill(r, tokens))
}

// refill reports the time for the bucket to hold one token. A non-positive
// rate never refills; the library's InfDuration stands in for "never".
func refill(r rate.Limit, tokens float64) time.Duration {
	if r <= 0 {
		return rate.InfDuration
	}
	missing := 1 - tokens
	if missing <= 0 {
		return 0
	}
	d := time.Duration(missing / float64(r) * float64(time.Second))
	if d > rate.InfDuration {
		return rate.InfDuration
	}
	return d
}

// ceilSeconds rounds a wait up to whole seconds (A-13: retry-after = the
// reservation delay rounded up).
func ceilSeconds(d time.Duration) time.Duration {
	s := math.Ceil(d.Seconds())
	if s >= math.MaxInt32 { // "never" must not overflow into a negative wait
		return rate.InfDuration
	}
	return time.Duration(s) * time.Second
}

func (l *Limiter) userBucket(id int64, now time.Time) *bucket {
	l.mu.Lock()
	defer l.mu.Unlock()
	e, ok := l.users[id]
	if !ok {
		e = newBucket(now, l.userBurst, l.userRate)
		l.users[id] = e
	} else {
		e.last = now
	}
	return e
}

func (l *Limiter) repoBucket(repo string, now time.Time) *bucket {
	l.mu.Lock()
	defer l.mu.Unlock()
	repo = strings.ToLower(repo)
	e, ok := l.repos[repo]
	if !ok {
		e = newBucket(now, l.repoBurst, l.repoRate)
		l.repos[repo] = e
	} else {
		e.last = now
	}
	return e
}

func (l *Limiter) httpBucket(id int64, now time.Time) *bucket {
	l.mu.Lock()
	defer l.mu.Unlock()
	e, ok := l.http[id]
	if !ok {
		e = newBucket(now, l.httpBurst, l.httpRate)
		l.http[id] = e
	} else {
		e.last = now
	}
	return e
}

// newBucket starts at full burst; the library's zero-time anchor clamps the
// first advance to full, so a fresh key is never throttled.
func newBucket(now time.Time, burst int, r rate.Limit) *bucket {
	return &bucket{lim: rate.NewLimiter(r, burst), last: now}
}

// bucket is one key's token bucket plus its last-activity time (the A-38
// eviction key; every check or consume is activity).
type bucket struct {
	lim  *rate.Limiter
	last time.Time
}

// evictIdle drops buckets with no activity for more than idleTTL. Shared by
// the Start loop and the tests.
func (l *Limiter) evictIdle() {
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	for id, e := range l.users {
		if now.Sub(e.last) > idleTTL {
			delete(l.users, id)
		}
	}
	for repo, e := range l.repos {
		if now.Sub(e.last) > idleTTL {
			delete(l.repos, repo)
		}
	}
	for id, e := range l.http {
		if now.Sub(e.last) > idleTTL {
			delete(l.http, id)
		}
	}
}
