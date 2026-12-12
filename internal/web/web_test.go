// Copyright 2026 The autopen Authors
// SPDX-License-Identifier: Apache-2.0

// C13 full-stack integration (REQ-53/REQ-54/A-32). These tests drive the
// REAL config/session/githubapp/policy/audit/ratelimit/web over real TLS to
// the fake and assert, for every one of the ten outcome codes, the exact
// audit JSON and the exact approval call, plus the A-32 no-secrets and the
// security-regression set, mirroring PLAN.md's MVP test matrix J1–J14.
package web

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"forgejo.tailf3731.ts.net/gigawhat/autopen/internal/githubapp"
	"forgejo.tailf3731.ts.net/gigawhat/autopen/internal/session"
)

// integReviewURL is the canonical review URL the fake's approve response
// carries; the APPROVED audit's review_url must equal it exactly.
const integReviewURL = "https://github.example/owner/repo/pull/42#pullreview-77"

// auditUniverse are the audit attributes that are always present on a
// break-glass line (the volatile ones plus the fixed envelope fields); the
// exact-key check allows these plus the per-code fact fields.
var auditUniverse = []string{"time", "level", "msg", "request_id", "received_at", "decided_at", "github_completed_at"}

// lastBreakGlass returns the most recent break_glass audit line parsed as a
// JSON object, or fails.
func lastBreakGlass(t *testing.T, s *integStack) map[string]any {
	t.Helper()
	lines := strings.Split(s.logs.String(), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			continue
		}
		if m["msg"] == "break_glass" {
			return m
		}
	}
	t.Fatalf("no break_glass audit line found in logs:\n%s", s.logs.String())
	return nil
}

// assertAudit asserts the exact non-volatile audit fields (want), the fields
// that must be absent, and the full key set (the A-19 universe plus want).
// request_id is volatile, so it is checked by format only.
func assertAudit(t *testing.T, s *integStack, want map[string]any, absent []string) {
	t.Helper()
	ev := lastBreakGlass(t, s)

	for k, v := range want {
		got, ok := ev[k]
		if !ok {
			t.Errorf("audit: missing %q (want %v)", k, v)
			continue
		}
		if !reflect.DeepEqual(got, v) {
			t.Errorf("audit: %s = %v, want %v", k, got, v)
		}
	}
	for _, k := range absent {
		if _, ok := ev[k]; ok {
			t.Errorf("audit: %s present, want absent (got %v)", k, ev[k])
		}
	}
	allowed := make(map[string]bool, len(want)+len(auditUniverse))
	for _, k := range auditUniverse {
		allowed[k] = true
	}
	for k := range want {
		allowed[k] = true
	}
	for k := range ev {
		if !allowed[k] {
			t.Errorf("audit: unexpected key %q (got %v)", k, ev[k])
		}
	}
	if id, ok := ev["request_id"].(string); !ok || !isHex32(id) {
		t.Errorf("audit: request_id not a 32-hex id (got %v)", ev["request_id"])
	}
}

func isHex32(s string) bool {
	if len(s) != 32 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= '0' && c <= '9':
		case c >= 'a' && c <= 'f':
		default:
			return false
		}
	}
	return true
}

// drain reads and closes a response body.
func drain(r *http.Response) {
	if r == nil || r.Body == nil {
		return
	}
	_, _ = io.Copy(io.Discard, r.Body)
	_ = r.Body.Close()
}

// get performs a GET and returns the (non-followed) response.
func (s *integStack) get(t *testing.T, u string) *http.Response {
	t.Helper()
	resp, err := s.client.Get(u)
	if err != nil {
		t.Fatalf("GET %s: %v", u, err)
	}
	return resp
}

// resolve turns a (possibly relative) Location into an absolute URL against
// the base of the redirect that carried it.
func resolve(base, loc string) string {
	b, err := url.Parse(base)
	if err != nil {
		return loc
	}
	r, err := url.Parse(loc)
	if err != nil {
		return loc
	}
	return b.ResolveReference(r).String()
}

// follow drives the OAuth login redirect chain from start (the web root) and
// returns the final non-redirect response.
func (s *integStack) follow(t *testing.T, start string) *http.Response {
	t.Helper()
	u := start
	for i := 0; i < 5; i++ {
		resp := s.get(t, u)
		if resp.StatusCode < 300 || resp.StatusCode >= 400 {
			return resp
		}
		loc := resp.Header.Get("Location")
		if loc == "" {
			drain(resp)
			t.Fatalf("%d without Location", resp.StatusCode)
		}
		drain(resp)
		u = resolve(u, loc)
	}
	t.Fatalf("redirect chain did not terminate from %s", start)
	return nil
}

// jarSessionCookie reads the sealed session cookie the login flow stored.
func (s *integStack) jarSessionCookie() string {
	u, _ := url.Parse(s.webURL())
	for _, c := range s.client.Jar.Cookies(u) {
		if c.Name == session.SessionCookieName {
			return c.Value
		}
	}
	return ""
}

// postIssue posts a break-glass request with the given session cookie and
// CSRF and returns the (non-followed) response.
func (s *integStack) postIssue(t *testing.T, cookieValue, csrf, prURL, reason string) *http.Response {
	t.Helper()
	form := url.Values{}
	form.Set("pr_url", prURL)
	form.Set("reason", reason)
	form.Set("csrf", csrf)
	req, err := http.NewRequest(http.MethodPost, s.webURL()+"/requests", strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if cookieValue != "" {
		req.Header.Set("Cookie", session.SessionCookieName+"="+cookieValue)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		t.Fatalf("POST /requests: %v", err)
	}
	return resp
}

// submit runs the canonical POST for a scenario: a direct session (the fast,
// deterministic path) with the form CSRF, posting the scenario's PR URL.
func (s *integStack) submit(t *testing.T, sc scen) *http.Response {
	t.Helper()
	cookie, csrf := s.sessionCookie(sc.userLogin, sc.userID, sc.oauthToken)
	return s.postIssue(t, cookie, csrf, s.prURLFor(sc), integReason)
}

// --- the ten outcome codes (REQ-53) ---------------------------------------

// TestApproved asserts the happy journey end to end: the exact approval call
// and the exact APPROVED audit.
func TestApproved(t *testing.T) {
	sc := happyScen()
	s := newIntegStack(t, sc, integOpt{})
	resp := s.submit(t, sc)
	defer drain(resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	// Exact approval call: event + commit_id exact, body carries the A-14
	// marker, the requester and the reason.
	body := s.gh.lastBody(http.MethodPost, "/pulls/42/reviews")
	var call struct {
		Event    string `json:"event"`
		Body     string `json:"body"`
		CommitID string `json:"commit_id"`
	}
	if err := json.Unmarshal([]byte(body), &call); err != nil {
		t.Fatalf("approval body not JSON: %v (%q)", err, body)
	}
	if call.Event != "APPROVE" {
		t.Errorf("approval event = %q, want APPROVE", call.Event)
	}
	if call.CommitID != integHeadSHA {
		t.Errorf("approval commit_id = %q, want %q", call.CommitID, integHeadSHA)
	}
	for _, want := range []string{githubapp.ReviewMarkerLine, "Requested by: @alice", "> " + integReason} {
		if !strings.Contains(call.Body, want) {
			t.Errorf("approval body missing %q:\n%s", want, call.Body)
		}
	}
	assertAudit(t, s, map[string]any{
		"level": "INFO", "msg": "break_glass",
		"requester_login": "alice", "requester_id": float64(42),
		"repo":                "owner/repo",
		"pr_number":           float64(42),
		"pr_url":              s.prURLFor(sc),
		"pr_head_sha":         integHeadSHA,
		"pr_title":            "Fix billing",
		"reason":              integReason,
		"installation_found":  true,
		"installation_id":     float64(777),
		"permission_evidence": map[string]any{"write_found": true, "level": "admin"},
		"prior_approval":      "none",
		"outcome":             "APPROVED",
		"code":                "APPROVED",
		"review_url":          integReviewURL,
	}, []string{"error_detail"})
}

// TestNotInstalled: the installation lookup 404s → NOT_INSTALLED (step 3).
// Public and private repos share this exact branch — the lifecycle stops
// before any repo-visibility fact is observed — so the no-leakage invariant
// (J5: identical message for public and private) is the pinned A-52 string.
func TestNotInstalled(t *testing.T) {
	sc := happyScen()
	sc.installStatus = http.StatusNotFound
	s := newIntegStack(t, sc, integOpt{})
	resp := s.submit(t, sc)
	body := bodyText(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if !strings.Contains(body, msgNotInstalled("owner/repo")) {
		t.Errorf("denial page missing %q:\n%s", msgNotInstalled("owner/repo"), body)
	}
	assertAudit(t, s, map[string]any{
		"level": "INFO", "msg": "break_glass",
		"requester_login": "alice", "requester_id": float64(42),
		"repo": "owner/repo", "pr_number": float64(42), "pr_url": s.prURLFor(sc),
		"reason": integReason, "installation_found": false,
		"outcome": "DENIED", "code": "NOT_INSTALLED",
	}, []string{"installation_id", "pr_head_sha", "pr_title", "permission_evidence", "prior_approval", "error_detail", "review_url", "github_completed_at"})
}

// TestNoWriteAccess: the collaborator lookup finds the requester at read →
// NO_WRITE_ACCESS (step 6).
func TestNoWriteAccess(t *testing.T) {
	sc := happyScen()
	sc.collabPermission = "read"
	s := newIntegStack(t, sc, integOpt{})
	resp := s.submit(t, sc)
	defer drain(resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	assertAudit(t, s, map[string]any{
		"level": "INFO", "msg": "break_glass",
		"requester_login": "alice", "requester_id": float64(42),
		"repo": "owner/repo", "pr_number": float64(42), "pr_url": s.prURLFor(sc),
		"pr_head_sha": integHeadSHA, "pr_title": "Fix billing",
		"reason": integReason, "installation_found": true, "installation_id": float64(777),
		"permission_evidence": map[string]any{"write_found": false, "level": "read"},
		"outcome":             "DENIED", "code": "NO_WRITE_ACCESS",
	}, []string{"prior_approval", "error_detail", "review_url", "github_completed_at"})
}

// TestPRNotOpen: the PR fetch 404s → PR_NOT_OPEN (step 4, A-49).
func TestPRNotOpen(t *testing.T) {
	sc := happyScen()
	sc.prStatus = http.StatusNotFound
	s := newIntegStack(t, sc, integOpt{})
	resp := s.submit(t, sc)
	defer drain(resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	assertAudit(t, s, map[string]any{
		"level": "INFO", "msg": "break_glass",
		"requester_login": "alice", "requester_id": float64(42),
		"repo": "owner/repo", "pr_number": float64(42), "pr_url": s.prURLFor(sc),
		"reason": integReason, "installation_found": true, "installation_id": float64(777),
		"outcome": "DENIED", "code": "PR_NOT_OPEN",
	}, []string{"pr_head_sha", "pr_title", "permission_evidence", "prior_approval", "error_detail", "review_url", "github_completed_at"})
}

// TestNotAuthor covers both J8 modes: with REQUIRE_AUTHOR=true a different
// author is denied NOT_AUTHOR (step 5); at the C2 default (false) the same
// non-author proceeds all the way to APPROVED.
func TestNotAuthor(t *testing.T) {
	sc := happyScen()
	sc.prAuthor, sc.prAuthorID = "bob", 99
	t.Run("require_author", func(t *testing.T) {
		s := newIntegStack(t, sc, integOpt{requireAuthor: true})
		resp := s.submit(t, sc)
		body := bodyText(t, resp)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, want 200", resp.StatusCode)
		}
		if !strings.Contains(body, msgNotAuthor()) {
			t.Errorf("denial page missing %q:\n%s", msgNotAuthor(), body)
		}
		assertAudit(t, s, map[string]any{
			"level": "INFO", "msg": "break_glass",
			"requester_login": "alice", "requester_id": float64(42),
			"repo": "owner/repo", "pr_number": float64(42), "pr_url": s.prURLFor(sc),
			"pr_head_sha": integHeadSHA, "pr_title": "Fix billing",
			"reason": integReason, "installation_found": true, "installation_id": float64(777),
			"outcome": "DENIED", "code": "NOT_AUTHOR",
		}, []string{"permission_evidence", "prior_approval", "error_detail", "review_url", "github_completed_at"})
	})
	t.Run("default_proceeds", func(t *testing.T) {
		s := newIntegStack(t, sc, integOpt{})
		resp := s.submit(t, sc)
		defer drain(resp)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, want 200", resp.StatusCode)
		}
		if s.gh.lastBody(http.MethodPost, "/pulls/42/reviews") == "" {
			t.Error("non-author made no approval call; default mode must proceed past the author step")
		}
		assertAudit(t, s, map[string]any{
			"level": "INFO", "msg": "break_glass",
			"requester_login": "alice", "requester_id": float64(42),
			"repo": "owner/repo", "pr_number": float64(42), "pr_url": s.prURLFor(sc),
			"pr_head_sha": integHeadSHA, "pr_title": "Fix billing",
			"reason": integReason, "installation_found": true, "installation_id": float64(777),
			"permission_evidence": map[string]any{"write_found": true, "level": "admin"},
			"prior_approval":      "none",
			"outcome":             "APPROVED", "code": "APPROVED", "review_url": integReviewURL,
		}, []string{"error_detail"})
	})
}

// TestAlreadyApproved: an App review on the current head → ALREADY_APPROVED
// (step 7, A-5/A-44).
func TestAlreadyApproved(t *testing.T) {
	sc := happyScen()
	sc.reviews = []reviewSpec{{id: 5, commitID: integHeadSHA, body: githubapp.ReviewMarkerLine + "\nold", login: sc.appSlug + "[bot]", userType: "Bot"}}
	s := newIntegStack(t, sc, integOpt{})
	resp := s.submit(t, sc)
	defer drain(resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	assertAudit(t, s, map[string]any{
		"level": "INFO", "msg": "break_glass",
		"requester_login": "alice", "requester_id": float64(42),
		"repo": "owner/repo", "pr_number": float64(42), "pr_url": s.prURLFor(sc),
		"pr_head_sha": integHeadSHA, "pr_title": "Fix billing",
		"reason": integReason, "installation_found": true, "installation_id": float64(777),
		"permission_evidence": map[string]any{"write_found": true, "level": "admin"},
		"prior_approval":      "current",
		"outcome":             "DENIED", "code": "ALREADY_APPROVED",
	}, []string{"error_detail", "review_url", "github_completed_at"})
}

// TestCooldown: a user at the per-user limit (burst 1, one token consumed by
// a prior approval) → COOLDOWN (step 8, A-13) with the retry hint in the
// message (J10).
func TestCooldown(t *testing.T) {
	sc := happyScen()
	s := newIntegStack(t, sc, integOpt{userPerHour: 1})
	// First request approves and consumes the single user token.
	first := s.submit(t, sc)
	drain(first)
	// Second request: the user window is empty → COOLDOWN.
	resp := s.submit(t, sc)
	body := bodyText(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if !strings.Contains(body, "Too many break-glass requests in the last hour") {
		t.Errorf("cooldown page missing the retry-hint message:\n%s", body)
	}
	assertAudit(t, s, map[string]any{
		"level": "INFO", "msg": "break_glass",
		"requester_login": "alice", "requester_id": float64(42),
		"repo": "owner/repo", "pr_number": float64(42), "pr_url": s.prURLFor(sc),
		"pr_head_sha": integHeadSHA, "pr_title": "Fix billing",
		"reason": integReason, "installation_found": true, "installation_id": float64(777),
		"permission_evidence": map[string]any{"write_found": true, "level": "admin"},
		"prior_approval":      "none",
		"outcome":             "DENIED", "code": "COOLDOWN",
	}, []string{"error_detail", "review_url", "github_completed_at"})
}

// TestRateLimited: six rapid requests from one user exceed the A-15 HTTP
// burst (5) → the sixth is RATE_LIMITED (429, step 1b).
func TestRateLimited(t *testing.T) {
	sc := happyScen()
	s := newIntegStack(t, sc, integOpt{userPerHour: 100, repoPerHour: 100})
	cookie, csrf := s.sessionCookie(sc.userLogin, sc.userID, sc.oauthToken)
	var resp *http.Response
	for i := 0; i < 6; i++ {
		resp = s.postIssue(t, cookie, csrf, s.prURLFor(sc), integReason)
		if i < 5 {
			drain(resp)
		}
	}
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("6th request status = %d, want 429", resp.StatusCode)
	}
	if ra := resp.Header.Get("Retry-After"); ra == "" {
		t.Errorf("missing Retry-After header on 429")
	}
	drain(resp)
	assertAudit(t, s, map[string]any{
		"level": "INFO", "msg": "break_glass",
		"requester_login": "alice", "requester_id": float64(42),
		"reason":  integReason,
		"outcome": "DENIED", "code": "RATE_LIMITED",
	}, []string{"repo", "pr_number", "pr_url", "pr_head_sha", "pr_title", "installation_found", "installation_id", "permission_evidence", "prior_approval", "error_detail", "review_url", "github_completed_at"})
}

// TestInvalidRequest: a PR URL on the wrong host fails ParsePRURL →
// INVALID_REQUEST (400, step 2, A-16).
func TestInvalidRequest(t *testing.T) {
	sc := happyScen()
	s := newIntegStack(t, sc, integOpt{})
	cookie, csrf := s.sessionCookie(sc.userLogin, sc.userID, sc.oauthToken)
	resp := s.postIssue(t, cookie, csrf, "https://evil.example/owner/repo/pull/42", integReason)
	defer drain(resp)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", resp.StatusCode)
	}
	assertAudit(t, s, map[string]any{
		"level": "INFO", "msg": "break_glass",
		"requester_login": "alice", "requester_id": float64(42),
		"reason":  integReason,
		"outcome": "DENIED", "code": "INVALID_REQUEST",
	}, []string{"repo", "pr_number", "pr_url", "pr_head_sha", "pr_title", "installation_found", "installation_id", "permission_evidence", "prior_approval", "error_detail", "review_url", "github_completed_at"})
}

// TestError: a 500 from the PR fetch → ERROR with the pinned error_detail
// (step 4). J12's context-deadline arm (A-18) is unit-owned — C8's
// requests_test drives an expired ctx through the same mapping, because a
// real 25 s deadline is not integration-testable in bounded time.
func TestError(t *testing.T) {
	sc := happyScen()
	sc.prStatus = http.StatusInternalServerError
	s := newIntegStack(t, sc, integOpt{})
	resp := s.submit(t, sc)
	defer drain(resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	assertAudit(t, s, map[string]any{
		"level": "INFO", "msg": "break_glass",
		"requester_login": "alice", "requester_id": float64(42),
		"repo": "owner/repo", "pr_number": float64(42), "pr_url": s.prURLFor(sc),
		"reason": integReason, "installation_found": true, "installation_id": float64(777),
		"error_detail": map[string]any{"github_status": float64(500), "github_request_id": "integ-req-500", "detail": "api_error"},
		"outcome":      "ERROR", "code": "ERROR",
	}, []string{"pr_head_sha", "pr_title", "permission_evidence", "prior_approval", "review_url", "github_completed_at"})
}

// --- shared helpers for the no-secrets / security / journey tests ----------

// countBreakGlass counts the break_glass audit lines in the captured logs.
func countBreakGlass(s *integStack) int {
	n := 0
	for _, line := range strings.Split(s.logs.String(), "\n") {
		if strings.Contains(line, `"msg":"break_glass"`) {
			n++
		}
	}
	return n
}

// bodyText reads and closes a response, returning its body.
func bodyText(t *testing.T, resp *http.Response) string {
	t.Helper()
	b, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	return string(b)
}

// findCookie returns the named cookie from a response's Set-Cookie set.
func findCookie(resp *http.Response, name string) *http.Cookie {
	for _, c := range resp.Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// assertCookieFlags pins the A-21 cookie flag set (Secure/HttpOnly/SameSite/
// Max-Age/Path) from a parsed Set-Cookie.
func assertCookieFlags(t *testing.T, c *http.Cookie, same http.SameSite, maxAge int, path string) {
	t.Helper()
	if c == nil {
		t.Fatal("cookie not found")
	}
	if !c.Secure {
		t.Error("cookie not Secure")
	}
	if !c.HttpOnly {
		t.Error("cookie not HttpOnly")
	}
	if c.SameSite != same {
		t.Errorf("SameSite = %v, want %v", c.SameSite, same)
	}
	if c.MaxAge != maxAge {
		t.Errorf("MaxAge = %d, want %d", c.MaxAge, maxAge)
	}
	if c.Path != path {
		t.Errorf("Path = %q, want %q", c.Path, path)
	}
}

// assertNoSecrets is the A-32/REQ-17 assertion: no secret material in the
// captured logs (the audit + the per-request logs). The GitHub-side calls
// intentionally carry tokens (that is the protocol), so only the server logs
// are scanned. extra carries this flow's cookie and CSRF values.
func assertNoSecrets(t *testing.T, s *integStack, extra ...string) {
	t.Helper()
	// SESSION_KEY is forbidden raw and base64 (REQ-17).
	forbidden := []string{"BEGIN RSA PRIVATE KEY", string(sessionKeyRaw), sessionKeyB64, integClientSecret, integUserToken, integInstallToken}
	forbidden = append(forbidden, extra...)
	for _, c := range s.gh.calls() {
		if strings.Contains(c.auth, "eyJ") { // an App JWT (header.payload.signature)
			forbidden = append(forbidden, strings.TrimPrefix(c.auth, "Bearer "))
		}
	}
	for _, f := range forbidden {
		if f == "" {
			continue
		}
		if strings.Contains(s.logs.String(), f) {
			t.Errorf("secret leaked into logs: %q…", f[:min(24, len(f))])
		}
	}
}

// --- J11: no-secrets-in-logs across every code + login/cancel/revoked -------

func TestNoSecretsInLogs(t *testing.T) {
	// drive runs the flow and returns the stack plus every cookie and CSRF
	// value it produced (the values the no-secrets scan must never find in
	// the logs). viaLogin drives the real OAuth chain; otherwise posts posts
	// direct-session POST /requests (badHost targets the INVALID_REQUEST
	// code, and >1 posts reach the rate-limited codes).
	drive := func(t *testing.T, sc scen, opt integOpt, viaLogin bool, posts int, badHost bool) (*integStack, []string) {
		t.Helper()
		s := newIntegStack(t, sc, opt)
		var extra []string
		if viaLogin {
			resp := s.follow(t, s.webURL()+"/")
			bodyText(t, resp)
			u, _ := url.Parse(s.webURL())
			for _, c := range s.client.Jar.Cookies(u) {
				extra = append(extra, c.Value)
			}
			return s, extra
		}
		v, csrf := s.sessionCookie(sc.userLogin, sc.userID, sc.oauthToken)
		extra = append(extra, v, csrf)
		prURL := s.prURLFor(sc)
		if badHost {
			prURL = "https://evil.example/owner/repo/pull/42"
		}
		for i := 0; i < posts; i++ {
			drain(s.postIssue(t, v, csrf, prURL, integReason))
		}
		return s, extra
	}
	flows := map[string]func(*testing.T) (*integStack, []string){
		"approved": func(t *testing.T) (*integStack, []string) {
			return drive(t, happyScen(), integOpt{}, false, 1, false)
		},
		"not_installed": func(t *testing.T) (*integStack, []string) {
			sc := happyScen()
			sc.installStatus = 404
			return drive(t, sc, integOpt{}, false, 1, false)
		},
		"no_write_access": func(t *testing.T) (*integStack, []string) {
			sc := happyScen()
			sc.collabPermission = "read"
			return drive(t, sc, integOpt{}, false, 1, false)
		},
		"pr_not_open": func(t *testing.T) (*integStack, []string) {
			sc := happyScen()
			sc.prStatus = 404
			return drive(t, sc, integOpt{}, false, 1, false)
		},
		"not_author": func(t *testing.T) (*integStack, []string) {
			sc := happyScen()
			sc.prAuthor, sc.prAuthorID = "bob", 99
			return drive(t, sc, integOpt{requireAuthor: true}, false, 1, false)
		},
		"already_approved": func(t *testing.T) (*integStack, []string) {
			sc := happyScen()
			sc.reviews = []reviewSpec{{id: 5, commitID: integHeadSHA, body: githubapp.ReviewMarkerLine, login: sc.appSlug + "[bot]", userType: "Bot"}}
			return drive(t, sc, integOpt{}, false, 1, false)
		},
		// userPerHour=1: the first post consumes the single user token
		// (APPROVED), the second hits COOLDOWN.
		"cooldown": func(t *testing.T) (*integStack, []string) {
			return drive(t, happyScen(), integOpt{userPerHour: 1}, false, 2, false)
		},
		// Six rapid posts from one user exceed the A-15 HTTP burst (5):
		// the sixth is RATE_LIMITED.
		"rate_limited": func(t *testing.T) (*integStack, []string) {
			return drive(t, happyScen(), integOpt{userPerHour: 100, repoPerHour: 100}, false, 6, false)
		},
		// A PR URL on the wrong host fails ParsePRURL (INVALID_REQUEST).
		"invalid": func(t *testing.T) (*integStack, []string) {
			return drive(t, happyScen(), integOpt{}, false, 1, true)
		},
		"error": func(t *testing.T) (*integStack, []string) {
			sc := happyScen()
			sc.prStatus = 500
			return drive(t, sc, integOpt{}, false, 1, false)
		},
		"login": func(t *testing.T) (*integStack, []string) {
			return drive(t, happyScen(), integOpt{}, true, 0, false)
		},
		"cancel": func(t *testing.T) (*integStack, []string) {
			sc := happyScen()
			sc.oauthCancel = true
			return drive(t, sc, integOpt{}, true, 0, false)
		},
		"revoked": func(t *testing.T) (*integStack, []string) {
			sc := happyScen()
			sc.userStatus = 401
			return drive(t, sc, integOpt{}, true, 0, false)
		},
	}
	for name, fn := range flows {
		t.Run(name, func(t *testing.T) {
			s, extra := fn(t)
			assertNoSecrets(t, s, extra...)
		})
	}
}

// --- J13: security regression (CSRF / cookie flags / OAuth state) -----------

func TestCSRF(t *testing.T) {
	sc := happyScen()
	s := newIntegStack(t, sc, integOpt{})
	cookie, csrf := s.sessionCookie(sc.userLogin, sc.userID, sc.oauthToken)
	// (a) a wrong CSRF token → 403 and no audit (A-21).
	resp := s.postIssue(t, cookie, "deadbeefdeadbeefdeadbeefdeadbeef", s.prURLFor(sc), integReason)
	drain(resp)
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("wrong-csrf status = %d, want 403", resp.StatusCode)
	}
	if n := countBreakGlass(s); n != 0 {
		t.Errorf("audit on CSRF fail = %d, want 0", n)
	}
	// (b) the correct CSRF token passes the check (not a 403).
	resp = s.postIssue(t, cookie, csrf, s.prURLFor(sc), integReason)
	drain(resp)
	if resp.StatusCode == http.StatusForbidden {
		t.Errorf("correct-csrf status = %d (403?)", resp.StatusCode)
	}
}

func TestOAuthState(t *testing.T) {
	// (a) a tampered state → 400, no session, no audit (REQ-37/A-21).
	// A jar-less client + an explicit state cookie isolates the state check
	// from the cookie jar's redirect bookkeeping.
	t.Run("mismatch", func(t *testing.T) {
		s := newIntegStack(t, happyScen(), integOpt{})
		resp := s.get(t, s.webURL()+"/")
		state := findCookie(resp, session.StateCookieName)
		drain(resp)
		if state == nil {
			t.Fatal("no state cookie on the home redirect")
		}
		nc := &http.Client{Transport: s.client.Transport}
		req, err := http.NewRequest(http.MethodGet, s.webURL()+"/login/callback?code=integ-code&state=evil-tampered-state", nil)
		if err != nil {
			t.Fatalf("build tampered callback: %v", err)
		}
		req.Header.Set("Cookie", session.StateCookieName+"="+state.Value)
		resp, err = nc.Do(req)
		if err != nil {
			t.Fatalf("tampered callback: %v", err)
		}
		drain(resp)
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("state-mismatch status = %d, want 400", resp.StatusCode)
		}
		if c := findCookie(resp, session.SessionCookieName); c != nil {
			t.Errorf("session cookie set on state mismatch")
		}
		if n := countBreakGlass(s); n != 0 {
			t.Errorf("audit on state mismatch = %d, want 0", n)
		}
	})
	// (b) a matching state → session established, 302 to the form (REQ-37).
	t.Run("match", func(t *testing.T) {
		s := newIntegStack(t, happyScen(), integOpt{})
		resp := s.follow(t, s.webURL()+"/")
		bodyText(t, resp)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("login ended %d, want 200", resp.StatusCode)
		}
		// the login flow stored a session cookie in the jar.
		if s.jarSessionCookie() == "" {
			t.Error("no session cookie after a matched-state login")
		}
	})
}

func TestCookieFlags(t *testing.T) {
	s := newIntegStack(t, happyScen(), integOpt{})
	// hop 1: the home page sets the state cookie (A-21 flags).
	resp := s.get(t, s.webURL()+"/")
	assertCookieFlags(t, findCookie(resp, session.StateCookieName), http.SameSiteLaxMode, 600, "/")
	authURL := resp.Header.Get("Location")
	drain(resp)
	// hop 2: the fake authorize → the web callback (?code&state).
	resp = s.get(t, authURL)
	cbURL := resp.Header.Get("Location")
	drain(resp)
	// hop 3: the successful callback sets the 8 h session cookie (A-21 flags).
	resp = s.get(t, cbURL)
	assertCookieFlags(t, findCookie(resp, session.SessionCookieName), http.SameSiteLaxMode, 28800, "/")
	drain(resp)
}

// --- J1/J2/J3: login flow edges ---------------------------------------------

func TestLoginCancelled(t *testing.T) {
	sc := happyScen()
	sc.oauthCancel = true
	s := newIntegStack(t, sc, integOpt{})
	resp := s.follow(t, s.webURL()+"/")
	body := bodyText(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("cancel status = %d, want 200", resp.StatusCode)
	}
	if !strings.Contains(body, msgSigninCancelled) {
		t.Errorf("cancel page missing %q:\n%s", msgSigninCancelled, body)
	}
	if c := findCookie(resp, session.SessionCookieName); c != nil {
		t.Errorf("session cookie set on cancel")
	}
	if n := countBreakGlass(s); n != 0 {
		t.Errorf("audit on cancel = %d, want 0", n)
	}
}

func TestTokenRevoked(t *testing.T) {
	sc := happyScen()
	sc.userStatus = http.StatusUnauthorized // VerifyUser 401 → ErrTokenInvalid
	s := newIntegStack(t, sc, integOpt{})
	resp := s.follow(t, s.webURL()+"/")
	body := bodyText(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("revoked status = %d, want 200", resp.StatusCode)
	}
	if !strings.Contains(body, msgSessionExpired) {
		t.Errorf("revoked page missing %q:\n%s", msgSessionExpired, body)
	}
	if c := findCookie(resp, session.SessionCookieName); c != nil {
		t.Errorf("session cookie set on a revoked token")
	}
}

// --- J7: PR-not-open variants share one message (no leakage, A-49) ----------

func TestPRNotOpenVariants(t *testing.T) {
	msg := "PR #42 is not open."
	t.Run("closed", func(t *testing.T) {
		sc := happyScen()
		sc.prState = "closed"
		s := newIntegStack(t, sc, integOpt{})
		body := bodyText(t, s.submit(t, sc))
		if !strings.Contains(body, msg) {
			t.Errorf("closed PR missing %q:\n%s", msg, body)
		}
	})
	t.Run("draft", func(t *testing.T) {
		sc := happyScen()
		sc.prState, sc.prDraft = "open", true
		s := newIntegStack(t, sc, integOpt{denyDrafts: true}) // C2 defaults true
		body := bodyText(t, s.submit(t, sc))
		if !strings.Contains(body, msg) {
			t.Errorf("draft PR missing %q:\n%s", msg, body)
		}
	})
}

// --- J9: a prior App approval on an older head re-approves (stale, A-5/A-10) --

func TestStaleReapproval(t *testing.T) {
	sc := happyScen()
	oldSHA := "0000000000000000000000000000000000000001"
	sc.reviews = []reviewSpec{{id: 5, commitID: oldSHA, body: githubapp.ReviewMarkerLine + "\nold", login: sc.appSlug + "[bot]", userType: "Bot"}}
	s := newIntegStack(t, sc, integOpt{})
	resp := s.submit(t, sc)
	body := bodyText(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if !strings.Contains(body, msgStaleHint) {
		t.Errorf("stale re-approval missing %q:\n%s", msgStaleHint, body)
	}
	if s.gh.lastBody(http.MethodPost, "/pulls/42/reviews") == "" {
		t.Error("stale re-approval made no approve call")
	}
	// A stale re-approval is a full APPROVED journey (every fact present), with
	// prior_approval=stale and no error_detail.
	assertAudit(t, s, map[string]any{
		"level": "INFO", "msg": "break_glass",
		"requester_login": "alice", "requester_id": float64(42),
		"repo": "owner/repo", "pr_number": float64(42), "pr_url": s.prURLFor(sc),
		"pr_head_sha": integHeadSHA, "pr_title": "Fix billing",
		"reason": integReason, "installation_found": true, "installation_id": float64(777),
		"permission_evidence": map[string]any{"write_found": true, "level": "admin"},
		"prior_approval":      "stale",
		"outcome":             "APPROVED", "code": "APPROVED", "review_url": integReviewURL,
	}, []string{"error_detail"})
}

// --- J12: a GitHub 429 on the approve step → ERROR honoring Retry-After ------

func TestErrorRateLimit(t *testing.T) {
	sc := happyScen()
	sc.approveStatus, sc.approveRetrySec = http.StatusTooManyRequests, 5
	s := newIntegStack(t, sc, integOpt{})
	resp := s.submit(t, sc)
	drain(resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	assertAudit(t, s, map[string]any{
		"level": "INFO", "msg": "break_glass",
		"requester_login": "alice", "requester_id": float64(42),
		"repo": "owner/repo", "pr_number": float64(42), "pr_url": s.prURLFor(sc),
		"pr_head_sha": integHeadSHA, "pr_title": "Fix billing",
		"reason": integReason, "installation_found": true, "installation_id": float64(777),
		"permission_evidence": map[string]any{"write_found": true, "level": "admin"},
		"prior_approval":      "none",
		"error_detail":        map[string]any{"github_status": float64(429), "retry_after": float64(5), "detail": "api_error"},
		"outcome":             "ERROR", "code": "ERROR",
	}, []string{"review_url"})
}

// --- J14: ops probes ----------------------------------------------------------

func TestProbes(t *testing.T) {
	s := newIntegStack(t, happyScen(), integOpt{})
	resp := s.get(t, s.webURL()+"/healthz")
	body := bodyText(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "ok") {
		t.Errorf("healthz = %d %q, want 200 ok", resp.StatusCode, body)
	}
	resp = s.get(t, s.webURL()+"/readyz")
	bodyText(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Errorf("readyz = %d, want 200", resp.StatusCode)
	}
	// One break-glass request so the labeled A-46 families have a series.
	sc := happyScen()
	cookie, csrf := s.sessionCookie(sc.userLogin, sc.userID, sc.oauthToken)
	drain(s.postIssue(t, cookie, csrf, s.prURLFor(sc), integReason))
	resp = s.get(t, s.webURL()+"/metrics")
	body = bodyText(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Errorf("metrics = %d, want 200", resp.StatusCode)
	}
	for _, name := range []string{"autopen_requests_total", "autopen_outcomes_total", "autopen_request_duration_seconds"} {
		if !strings.Contains(body, name) {
			t.Errorf("metrics missing %s", name)
		}
	}
	// J14: the duration histogram spans KPI 1's 30 s bound (A-46 buckets).
	if !strings.Contains(body, `le="30"`) || !strings.Contains(body, `le="+Inf"`) {
		t.Errorf("duration histogram does not span the 30 s KPI-1 bound:\n%s", body)
	}
}
