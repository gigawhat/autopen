// Copyright 2026 The autopen Authors
// SPDX-License-Identifier: Apache-2.0

package web

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"forgejo.tailf3731.ts.net/gigawhat/autopen/internal/audit"
	"forgejo.tailf3731.ts.net/gigawhat/autopen/internal/githubapp"
	"forgejo.tailf3731.ts.net/gigawhat/autopen/internal/ratelimit"
	"forgejo.tailf3731.ts.net/gigawhat/autopen/internal/session"
)

// doURL issues a request over the wire (httptest server) so the full
// handler chain runs; returns the response.
func doURL(t *testing.T, method, target string) *httptest.ResponseRecorder {
	t.Helper()
	req, err := http.NewRequest(method, target, nil)
	if err != nil {
		t.Fatalf("doURL: %v", err)
	}
	client := http.Client{}
	res, err := client.Do(req)
	if err != nil {
		t.Fatalf("doURL %s %s: %v", method, target, err)
	}
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatalf("doURL read: %v", err)
	}
	rec := httptest.NewRecorder()
	rec.Code = res.StatusCode
	for k, v := range res.Header {
		rec.Header()[k] = v
	}
	rec.Body.Write(body)
	return rec
}

// testPRURL is the canonical PR URL the lifecycle tests submit (the
// lifecycleConfig web host).
const testPRURL = "https://gh.example/owner/repo/pull/42"

const testReason = "hotfix for the billing crash"

// requestSetup returns a server wired to a happy-path emulator and an
// authenticated session for the verified user alice/42.
func requestSetup(t *testing.T, userPerHour, repoPerHour int) (*testServer, *ghEmulator, *session.Session, *http.Cookie) {
	t.Helper()
	em := newEmulator()
	tsv := newTestServer(t, em, lifecycleConfig(), userPerHour, repoPerHour)
	sess, cookie := newSessionFixture(t, "alice", 42, "ghs_test_user_token", tsv.key)
	return tsv, em, sess, cookie
}

// postIssue is POST /requests with the given values.
func (tsv *testServer) postIssue(t *testing.T, sess *session.Session, prURL, reason string, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	return tsv.do(t, "POST", "/requests", requestForm(sess, prURL, reason), cookie)
}

// assertAuditCode is a convenience for checkAudit(1) + code/outcome.
func (tsv *testServer) assertAuditCode(t *testing.T, wantCode, wantOutcome string) map[string]any {
	t.Helper()
	ev := tsv.checkAudit(t, 1)
	if ev == nil {
		t.Fatal("no audit event")
	}
	if ev["code"] != wantCode || ev["outcome"] != wantOutcome {
		t.Fatalf("audit code/outcome = %v/%v, want %v/%v", ev["code"], ev["outcome"], wantCode, wantOutcome)
	}
	return ev
}

// --- Steps 1/1a/1b: authn, CSRF, HTTP rate limit (no-audit + one audit) ---

// TestRequestsNoSession: no cookie → 302 to login, no audit (A-11).
func TestRequestsNoSession(t *testing.T) {
	tsv, em, sess, _ := requestSetup(t, 5, 20)
	_ = em
	rec := tsv.postIssue(t, sess, testPRURL, testReason, nil)
	if rec.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != "/" {
		t.Errorf("Location = %q, want /", loc)
	}
	tsv.checkAudit(t, 0)
}

// TestRequestsBadSession: a tampered cookie → 302 to login, no audit (A-11).
func TestRequestsBadSession(t *testing.T) {
	tsv, _, sess, cookie := requestSetup(t, 5, 20)
	v := []byte(cookie.Value)
	if len(v) == 0 {
		t.Fatal("empty cookie")
	}
	v[len(v)-1] = v[len(v)-1] ^ 1
	tampered := *cookie
	tampered.Value = string(v)
	rec := tsv.postIssue(t, sess, testPRURL, testReason, &tampered)
	if rec.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302", rec.Code)
	}
	tsv.checkAudit(t, 0)
}

// TestRequestsRevokedToken: a 401 on verify → session cleared, 302 with the
// notice, no audit (REQ-38/A-11).
func TestRequestsRevokedToken(t *testing.T) {
	tsv, em, sess, cookie := requestSetup(t, 5, 20)
	em.userStatus = 401
	rec := tsv.postIssue(t, sess, testPRURL, testReason, cookie)
	if rec.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != "/?notice=session_expired" {
		t.Errorf("Location = %q, want /?notice=session_expired", loc)
	}
	raw := rec.Header().Get("Set-Cookie")
	if !strings.Contains(raw, session.SessionCookieName) || !strings.Contains(raw, "Max-Age=0") {
		t.Errorf("session cookie not cleared: %q", raw)
	}
	tsv.checkAudit(t, 0)
}

// TestRequestsGitHubDownOnVerify: a non-401 GitHub failure on verify → 503,
// no audit (A-11: no verified identity).
func TestRequestsGitHubDownOnVerify(t *testing.T) {
	tsv, em, sess, cookie := requestSetup(t, 5, 20)
	em.userStatus = 500
	rec := tsv.postIssue(t, sess, testPRURL, testReason, cookie)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rec.Code)
	}
	tsv.checkAudit(t, 0)
}

// TestRequestsCSRF: a mismatched CSRF token → 403, no audit (A-11).
func TestRequestsCSRF(t *testing.T) {
	tsv, _, _, cookie := requestSetup(t, 5, 20)
	q := url.Values{}
	q.Set("pr_url", testPRURL)
	q.Set("reason", testReason)
	q.Set("csrf", "deadbeef") // not the session token
	rec := tsv.do(t, "POST", "/requests", q.Encode(), cookie)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	tsv.checkAudit(t, 0)
}

// TestRequestsHTTPRateLimited: the sixth request within the A-15 window →
// 429 with Retry-After, audited as RATE_LIMITED.
func TestRequestsHTTPRateLimited(t *testing.T) {
	tsv, em, sess, cookie := requestSetup(t, 5, 20)
	_ = em
	var last *httptest.ResponseRecorder
	for i := 0; i < 6; i++ {
		last = tsv.postIssue(t, sess, testPRURL, "too short", cookie)
	}
	if last.Code != http.StatusTooManyRequests {
		t.Fatalf("6th request status = %d, want 429", last.Code)
	}
	ra := last.Header().Get("Retry-After")
	secs, err := strconv.Atoi(ra)
	if err != nil || secs <= 0 || secs > 10 {
		t.Errorf("Retry-After = %q, want a positive small number of seconds", ra)
	}
	ev := tsv.checkAudit(t, 6) // five INVALID_REQUEST + one RATE_LIMITED
	if ev["code"] != "RATE_LIMITED" || ev["outcome"] != "DENIED" {
		t.Errorf("last audit = %v/%v, want RATE_LIMITED/DENIED", ev["code"], ev["outcome"])
	}
}

// --- Step 2: parse (400 INVALID_REQUEST) ---

// TestRequestsInvalidURL: a bad PR URL → 400, form re-render with the pinned
// message and values preserved, audited INVALID_REQUEST.
func TestRequestsInvalidURL(t *testing.T) {
	bad := []string{
		"http://github.com/owner/repo/pull/42",  // non-https
		"https://gitlab.com/owner/repo/pull/42", // host ≠ webHost
		"https://gh.example/owner/repo",         // malformed path
		"https://gh.example/owner/repo/pull/0",  // bad number
		"https://gh.example/owner/repo/x/42",    // wrong segment
	}
	for _, u := range bad {
		t.Run(u, func(t *testing.T) {
			tsv, _, sess, cookie := requestSetup(t, 5, 20)
			rec := tsv.postIssue(t, sess, u, testReason, cookie)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400", rec.Code)
			}
			body := rec.Body.String()
			if !strings.Contains(body, "The PR URL must look like https://gh.example/{owner}/{repo}/pull/{n} on the configured GitHub host.") {
				t.Error("pinned invalid-URL message missing")
			}
			if !strings.Contains(body, `value="`+u+`"`) {
				t.Error("submitted PR URL not preserved on re-render")
			}
			if !strings.Contains(body, `>`+testReason+`<`) {
				t.Error("submitted reason not preserved on re-render")
			}
			ev := tsv.assertAuditCode(t, "INVALID_REQUEST", "DENIED")
			if ev["pr_number"] != nil {
				t.Errorf("pr_number = %v, want omitted (undetermined)", ev["pr_number"])
			}
		})
	}
}

// TestRequestsInvalidReason: a too-short reason → 400, pinned message,
// reason preserved + auto-escaped, audited INVALID_REQUEST with the
// determined PR fields.
func TestRequestsInvalidReason(t *testing.T) {
	tsv, _, sess, cookie := requestSetup(t, 5, 20)
	raw := "<script>" // 9 chars: below the 10-char minimum
	rec := tsv.postIssue(t, sess, testPRURL, raw, cookie)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Reason must be between 10 and 5000 characters.") {
		t.Error("pinned invalid-reason message missing")
	}
	assertEscaped(t, body, raw)
	ev := tsv.assertAuditCode(t, "INVALID_REQUEST", "DENIED")
	if ev["pr_number"] != float64(42) {
		t.Errorf("pr_number = %v, want 42", ev["pr_number"])
	}
	if ev["pr_url"] != testPRURL {
		t.Errorf("pr_url = %v, want %v", ev["pr_url"], testPRURL)
	}

	// The 5000-char upper bound.
	long := strings.Repeat("a", 5001)
	rec = tsv.postIssue(t, sess, testPRURL, long, cookie)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d for an over-long reason, want 400", rec.Code)
	}
	tsv.checkAudit(t, 2)
}

// --- Step 3: installation ---

// TestRequestsNotInstalled: a 404 installation → DENIED NOT_INSTALLED with
// the pinned message; the audit carries installation_found=false and no id.
func TestRequestsNotInstalled(t *testing.T) {
	tsv, em, sess, cookie := requestSetup(t, 5, 20)
	em.installStatus = 404
	rec := tsv.postIssue(t, sess, testPRURL, testReason, cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (A-40)", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "autopen is not installed on owner/repo. A repository admin can install the autopen GitHub App to enable break-glass approvals.") {
		t.Error("pinned NOT_INSTALLED message missing")
	}
	ev := tsv.assertAuditCode(t, "NOT_INSTALLED", "DENIED")
	if ev["installation_found"] != false {
		t.Errorf("installation_found = %v, want false", ev["installation_found"])
	}
	if ev["installation_id"] != nil {
		t.Errorf("installation_id = %v, want omitted", ev["installation_id"])
	}
}

// --- Step 4: PR state ---

// TestRequestsPRNotOpen404: a 404 PR fetch → PR_NOT_OPEN (A-49), pinned
// message, 200.
func TestRequestsPRNotOpen404(t *testing.T) {
	tsv, em, sess, cookie := requestSetup(t, 5, 20)
	em.prStatus = 404
	rec := tsv.postIssue(t, sess, testPRURL, testReason, cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (A-40)", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "PR #42 is not open.") {
		t.Error("pinned PR_NOT_OPEN message missing")
	}
	ev := tsv.assertAuditCode(t, "PR_NOT_OPEN", "DENIED")
	if ev["installation_id"] != float64(777) {
		t.Errorf("installation_id = %v, want 777", ev["installation_id"])
	}
}

// TestRequestsPRClosed: a closed PR → PR_NOT_OPEN.
func TestRequestsPRClosed(t *testing.T) {
	tsv, em, sess, cookie := requestSetup(t, 5, 20)
	em.prState = "closed"
	rec := tsv.postIssue(t, sess, testPRURL, testReason, cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	tsv.assertAuditCode(t, "PR_NOT_OPEN", "DENIED")
}

// TestRequestsDraftDenied: a draft PR with AllowDrafts=false → PR_NOT_OPEN.
func TestRequestsDraftDenied(t *testing.T) {
	em := newEmulator()
	cfg := lifecycleConfig() // AllowDrafts defaults true
	cfg.AllowDrafts = false
	em.prDraft = true
	tsv := newTestServer(t, em, cfg, 5, 20)
	sess, cookie := newSessionFixture(t, "alice", 42, "ghs_test_user_token", tsv.key)

	rec := tsv.postIssue(t, sess, testPRURL, testReason, cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	tsv.assertAuditCode(t, "PR_NOT_OPEN", "DENIED")
}

// TestRequestsNotAuthor: author-only mode with a different author →
// NOT_AUTHOR with the pinned message.
func TestRequestsNotAuthor(t *testing.T) {
	em := newEmulator()
	cfg := lifecycleConfig()
	cfg.RequireAuthor = true
	em.prAuthor = "bob"
	em.prAuthorID = 99
	tsv := newTestServer(t, em, cfg, 5, 20)
	sess, cookie := newSessionFixture(t, "alice", 42, "ghs_test_user_token", tsv.key)

	rec := tsv.postIssue(t, sess, testPRURL, testReason, cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "Only the PR author can break glass for this PR (author-only mode is enabled).") {
		t.Error("pinned NOT_AUTHOR message missing")
	}
	tsv.assertAuditCode(t, "NOT_AUTHOR", "DENIED")
}

// --- Step 6: permission ---

// TestRequestsNoWriteAccess: a read-level collaborator → NO_WRITE_ACCESS
// with the found level in the message and the audit evidence.
func TestRequestsNoWriteAccess(t *testing.T) {
	tsv, em, sess, cookie := requestSetup(t, 5, 20)
	em.collabPermission = "READ"
	rec := tsv.postIssue(t, sess, testPRURL, testReason, cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "write access not found for @alice. (found: read)") {
		t.Error("pinned NO_WRITE_ACCESS message missing")
	}
	ev := tsv.assertAuditCode(t, "NO_WRITE_ACCESS", "DENIED")
	pe, ok := ev["permission_evidence"].(map[string]any)
	if !ok {
		t.Fatalf("permission_evidence = %v, want an object", ev["permission_evidence"])
	}
	if pe["write_found"] != false || pe["level"] != "read" {
		t.Errorf("permission_evidence = %v, want {write_found:false level:read}", pe)
	}
}

// TestRequestsNotCollaborator: an absent collaborator → NO_WRITE_ACCESS
// without the found-level suffix.
func TestRequestsNotCollaborator(t *testing.T) {
	tsv, em, sess, cookie := requestSetup(t, 5, 20)
	em.collabPermission = "" // absent
	rec := tsv.postIssue(t, sess, testPRURL, testReason, cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "write access not found for @alice.") {
		t.Error("pinned NO_WRITE_ACCESS message missing")
	}
	if strings.Contains(body, "(found:") {
		t.Error("found-level suffix present for an absent collaborator")
	}
	ev := tsv.assertAuditCode(t, "NO_WRITE_ACCESS", "DENIED")
	pe := ev["permission_evidence"].(map[string]any)
	if pe["write_found"] != false {
		t.Errorf("write_found = %v, want false", pe["write_found"])
	}
	if _, hasLevel := pe["level"]; hasLevel {
		t.Errorf("level key = %v, want omitted", pe["level"])
	}
}

// --- Step 7: idempotency ---

// TestRequestsAlreadyApproved: a prior App review on the current head →
// ALREADY_APPROVED with the short SHA.
func TestRequestsAlreadyApproved(t *testing.T) {
	tsv, em, sess, cookie := requestSetup(t, 5, 20)
	em.reviews = []ghReview{{
		id: 1, commitID: headSHA40,
		body:     githubapp.ReviewMarkerLine,
		login:    "autopen[bot]",
		userType: "Bot",
	}}
	rec := tsv.postIssue(t, sess, testPRURL, testReason, cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "autopen already approved this PR on the current commit a1a1a1a.") {
		t.Error("pinned ALREADY_APPROVED message missing")
	}
	ev := tsv.assertAuditCode(t, "ALREADY_APPROVED", "DENIED")
	if ev["prior_approval"] != "current" {
		t.Errorf("prior_approval = %v, want current", ev["prior_approval"])
	}
}

// --- Step 8: cooldowns ---

// TestRequestsCooldown: with a 1/hour user window, the second request
// (after the first consumed it) → COOLDOWN with the 3600 s retry.
func TestRequestsCooldown(t *testing.T) {
	em := newEmulator()
	cfg := lifecycleConfig()
	tsv := newTestServer(t, em, cfg, 1, 20)
	sess, cookie := newSessionFixture(t, "alice", 42, "ghs_test_user_token", tsv.key)

	first := tsv.postIssue(t, sess, testPRURL, testReason, cookie)
	if first.Code != http.StatusOK {
		t.Fatalf("first request status = %d, want 200", first.Code)
	}
	tsv.assertAuditCode(t, "APPROVED", "APPROVED")

	second := tsv.postIssue(t, sess, testPRURL, testReason, cookie)
	if second.Code != http.StatusOK {
		t.Fatalf("second request status = %d, want 200 (A-40)", second.Code)
	}
	body := second.Body.String()
	if !strings.Contains(body, "Too many break-glass requests in the last hour (per-user or per-repository limit). Retry after 3600 s.") {
		t.Error("pinned COOLDOWN message missing")
	}
	if !strings.Contains(body, ">3600 s") {
		t.Error("retry-after row missing from the result page")
	}
	ev := tsv.checkAudit(t, 2)
	if ev["code"] != "COOLDOWN" || ev["outcome"] != "DENIED" {
		t.Errorf("last audit = %v/%v, want COOLDOWN/DENIED", ev["code"], ev["outcome"])
	}
}

// --- GitHub failures (ERROR) ---

// TestRequestsGitHub500: a 500 from the installation lookup → ERROR with
// the api_error detail and the status in the message.
func TestRequestsGitHub500(t *testing.T) {
	tsv, em, sess, cookie := requestSetup(t, 5, 20)
	em.installStatus = 500
	rec := tsv.postIssue(t, sess, testPRURL, testReason, cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (A-40)", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "The GitHub request failed (HTTP 500). Please retry or contact a maintainer.") {
		t.Error("pinned api_error message missing")
	}
	ev := tsv.assertAuditCode(t, "ERROR", "ERROR")
	d, ok := ev["error_detail"].(map[string]any)
	if !ok {
		t.Fatalf("error_detail = %v, want an object", ev["error_detail"])
	}
	if d["detail"] != "api_error" || d["github_status"] != float64(500) {
		t.Errorf("error_detail = %v, want api_error/500", d)
	}
}

// TestRequestsGitHubRateLimit: a 403 with Retry-After → ERROR with the
// rate-limit message and the retry_after detail.
func TestRequestsGitHubRateLimit(t *testing.T) {
	tsv, em, sess, cookie := requestSetup(t, 5, 20)
	em.installStatus = 403
	em.retryAfterSecs = 60
	rec := tsv.postIssue(t, sess, testPRURL, testReason, cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (A-40)", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "GitHub rate-limited the request. Please retry in 60 s.") {
		t.Error("pinned rate-limit message missing")
	}
	ev := tsv.assertAuditCode(t, "ERROR", "ERROR")
	d := ev["error_detail"].(map[string]any)
	if d["detail"] != "api_error" || d["github_status"] != float64(403) || d["retry_after"] != float64(60) {
		t.Errorf("error_detail = %v, want api_error/403/60", d)
	}
}

// TestRequestsLookupTruncated: the A-12 collaborator cap → ERROR with the
// permission_lookup_truncated detail.
func TestRequestsLookupTruncated(t *testing.T) {
	tsv, em, sess, cookie := requestSetup(t, 5, 20)
	em.collabPermission = "WRITE"
	em.collabNext = true // hasNextPage on every page → the 10-page cap
	rec := tsv.postIssue(t, sess, testPRURL, testReason, cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (A-40)", rec.Code)
	}
	ev := tsv.assertAuditCode(t, "ERROR", "ERROR")
	d := ev["error_detail"].(map[string]any)
	if d["detail"] != "permission_lookup_truncated" {
		t.Errorf("error_detail.detail = %v, want permission_lookup_truncated", d["detail"])
	}
	if _, hasStatus := d["github_status"]; hasStatus {
		t.Errorf("github_status = %v, want omitted (the cap is local)", d["github_status"])
	}
}

// TestRequestsTimeoutMapping: a deadline in ctx → the timeout detail and
// message (unit level; the 25 s constant A-18 supplies the deadline).
func TestRequestsTimeoutMapping(t *testing.T) {
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	f := mapGitHubFailure(ctx, ctx.Err())
	if f.detail.Detail != "timeout" {
		t.Errorf("detail = %q, want timeout", f.detail.Detail)
	}
	if f.msg != "The GitHub request timed out. Please retry." {
		t.Errorf("message = %q", f.msg)
	}
}

// --- Step 9/10: approve + success ---

// TestRequestsApproveCommitMoved: a 422 from Approve → commit_moved.
func TestRequestsApproveCommitMoved(t *testing.T) {
	tsv, em, sess, cookie := requestSetup(t, 5, 20)
	em.approveStatus = 422
	rec := tsv.postIssue(t, sess, testPRURL, testReason, cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (A-40)", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "The PR changed after we checked it. Please submit the request again.") {
		t.Error("pinned commit_moved message missing")
	}
	ev := tsv.assertAuditCode(t, "ERROR", "ERROR")
	d := ev["error_detail"].(map[string]any)
	if d["detail"] != "commit_moved" {
		t.Errorf("error_detail.detail = %v, want commit_moved", d["detail"])
	}
}

// TestRequestsApproved: the full happy path — the success page carries the
// pinned message, the code-owner caveat and the request id; the audit is
// APPROVED with the review URL; the review body is the A-14 template pinned
// to the step-4 head SHA.
func TestRequestsApproved(t *testing.T) {
	tsv, em, sess, cookie := requestSetup(t, 5, 20)
	rec := tsv.postIssue(t, sess, testPRURL, testReason, cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Approved. View the review on GitHub: ") {
		t.Error("pinned success message missing")
	}
	if !strings.Contains(body, em.approveURL) {
		t.Error("review URL missing from the success page")
	}
	if !strings.Contains(body, "may not make the PR mergeable") {
		t.Error("code-owner caveat missing (A-22)")
	}
	if strings.Contains(body, "Note: an earlier autopen approval was on an older commit") {
		t.Error("stale hint must NOT appear on a fresh approval")
	}
	id := rec.Header().Get("X-Request-Id")
	if !strings.Contains(body, id) {
		t.Error("request id missing from the success page")
	}

	ev := tsv.assertAuditCode(t, "APPROVED", "APPROVED")
	if ev["review_url"] != em.approveURL {
		t.Errorf("review_url = %v, want %v", ev["review_url"], em.approveURL)
	}
	if ev["pr_head_sha"] != headSHA40 {
		t.Errorf("pr_head_sha = %v, want %v", ev["pr_head_sha"], headSHA40)
	}
	if ev["reason"] != testReason {
		t.Errorf("reason = %v, want %v (verbatim)", ev["reason"], testReason)
	}
	if ev["prior_approval"] != "none" {
		t.Errorf("prior_approval = %v, want none", ev["prior_approval"])
	}
	if ev["github_completed_at"] == nil {
		t.Error("github_completed_at missing on the approved path")
	}

	// The review body is the exact A-14 template.
	var created struct {
		Body     string `json:"body"`
		CommitID string `json:"commit_id"`
		Event    string `json:"event"`
	}
	if err := json.Unmarshal([]byte(em.approveBody), &created); err != nil {
		t.Fatalf("captured review body: %v", err)
	}
	if created.Event != "APPROVE" {
		t.Errorf("event = %q, want APPROVE", created.Event)
	}
	if created.CommitID != headSHA40 {
		t.Errorf("commit_id = %q, want the step-4 head SHA %q (A-17)", created.CommitID, headSHA40)
	}
	wantBody := githubapp.BuildReviewBody("alice", testReason, id)
	if created.Body != wantBody {
		t.Errorf("review body = %q, want %q", created.Body, wantBody)
	}
}

// TestRequestsApprovedStale: a prior App review on an older head → success
// with the stale hint and prior_approval=stale.
func TestRequestsApprovedStale(t *testing.T) {
	tsv, em, sess, cookie := requestSetup(t, 5, 20)
	em.reviews = []ghReview{{
		id:       1,
		commitID: strings.Repeat("b2", 20), // an older head
		body:     githubapp.ReviewMarkerLine,
		login:    "autopen[bot]",
		userType: "Bot",
	}}
	rec := tsv.postIssue(t, sess, testPRURL, testReason, cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "Note: an earlier autopen approval was on an older commit; this approval applies to the current head.") {
		t.Error("stale hint missing")
	}
	ev := tsv.assertAuditCode(t, "APPROVED", "APPROVED")
	if ev["prior_approval"] != "stale" {
		t.Errorf("prior_approval = %v, want stale", ev["prior_approval"])
	}
}

// --- Probes and infra routes ---

// TestHealthz: GET /healthz → 200 "ok".
func TestHealthz(t *testing.T) {
	tsv, _, _, _ := requestSetup(t, 5, 20)
	rec := tsv.do(t, "GET", "/healthz", "")
	if rec.Code != http.StatusOK || rec.Body.String() != "ok" {
		t.Fatalf("GET /healthz = %d %q, want 200 ok", rec.Code, rec.Body.String())
	}
	checkHeaders(t, rec)
	tsv.checkAudit(t, 0)
}

// TestReadyz: 200 "ready" iff the config validates and the service is not
// shutting down; no GitHub calls (A-23). The handler is built directly on
// a still-valid config: the test server's emulator URLs are http:// and
// would fail the re-validation.
func TestReadyz(t *testing.T) {
	cfg := validConfig()
	shut := false
	h := New(cfg, githubapp.New(cfg), ratelimit.New(5, 20),
		audit.NewEmitter(slog.New(slog.NewJSONHandler(io.Discard, nil))),
		prometheus.NewRegistry(), func() bool { return shut })
	ts := httptest.NewServer(h)
	t.Cleanup(ts.Close)

	rec := doURL(t, "GET", ts.URL+"/readyz")
	if rec.Code != http.StatusOK || rec.Body.String() != "ready" {
		t.Fatalf("GET /readyz = %d %q, want 200 ready", rec.Code, rec.Body.String())
	}
	checkHeaders(t, rec)

	shut = true
	rec = doURL(t, "GET", ts.URL+"/readyz")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("GET /readyz while shutting down = %d, want 503", rec.Code)
	}
}

// TestMetrics: GET /metrics renders the three pinned A-46 metrics.
func TestMetrics(t *testing.T) {
	tsv, _, sess, cookie := requestSetup(t, 5, 20)
	tsv.postIssue(t, sess, testPRURL, testReason, cookie)

	rec := tsv.do(t, "GET", "/metrics", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /metrics = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, name := range []string{
		"autopen_requests_total",
		"autopen_outcomes_total",
		"autopen_request_duration_seconds",
	} {
		if !strings.Contains(body, "# HELP "+name) || !strings.Contains(body, "# TYPE "+name) {
			t.Errorf("metrics output missing %s", name)
		}
	}
	if !strings.Contains(body, `code="APPROVED"`) {
		t.Error("APPROVED outcome counter missing")
	}
}

// TestStaticCSS: GET /static/style.css → 200 text/css.
func TestStaticCSS(t *testing.T) {
	tsv, _, _, _ := requestSetup(t, 5, 20)
	rec := tsv.do(t, "GET", "/static/style.css", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /static/style.css = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/css") {
		t.Errorf("Content-Type = %q, want text/css", ct)
	}
	checkHeaders(t, rec)
}

// TestMiddlewareOnAllRoutes: the pinned chain (request-id → headers →
// metrics) applies even to the mux's default 404.
func TestMiddlewareOnAllRoutes(t *testing.T) {
	tsv, _, _, _ := requestSetup(t, 5, 20)
	rec := tsv.do(t, "GET", "/nope", "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET /nope = %d, want 404", rec.Code)
	}
	checkHeaders(t, rec)
	assertNoInlineAssets(t, rec.Body.String())

	mrec := tsv.do(t, "GET", "/metrics", "")
	body := mrec.Body.String()
	if !strings.Contains(body, `route="other"`) {
		t.Error("the 404 request was not recorded with route=other")
	}
}

// TestLogout: a logged-in POST /logout clears the session and redirects; a
// CSRF mismatch is a 403.
func TestLogout(t *testing.T) {
	tsv, _, sess, cookie := requestSetup(t, 5, 20)

	q := url.Values{}
	q.Set("csrf", sess.CSRF)
	rec := tsv.do(t, "POST", "/logout", q.Encode(), cookie)
	if rec.Code != http.StatusFound {
		t.Fatalf("POST /logout = %d, want 302", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != "/" {
		t.Errorf("Location = %q, want /", loc)
	}
	raw := rec.Header().Get("Set-Cookie")
	if !strings.Contains(raw, session.SessionCookieName) || !strings.Contains(raw, "Max-Age=0") {
		t.Errorf("session cookie not cleared: %q", raw)
	}
	tsv.checkAudit(t, 0)

	bad := url.Values{}
	bad.Set("csrf", "deadbeef")
	rec = tsv.do(t, "POST", "/logout", bad.Encode(), cookie)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("POST /logout with bad CSRF = %d, want 403", rec.Code)
	}
}
