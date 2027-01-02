// Copyright 2026 The autopen Authors
// SPDX-License-Identifier: Apache-2.0

package githubapp

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"forgejo.tailf3731.ts.net/gigawhat/autopen/internal/config"
)

// errorReporter is satisfied by *testing.T; handlers run in server
// goroutines and report through it.
type errorReporter interface {
	Errorf(format string, args ...any)
}

// testAppKey generates an RSA keypair; returns the PEM (for config) and the
// public key (for the fake to verify App JWTs). No checked-in key material.
func testAppKey(t *testing.T) (pemBytes []byte, pub *rsa.PublicKey) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der := x509.MarshalPKCS1PrivateKey(key)
	return pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: der}), &key.PublicKey
}

// fakeKnobs are the per-test behaviors, guarded by fakeGitHub.mu (handlers
// read under the lock; tests write via (*fakeGitHub).set).
type fakeKnobs struct {
	installStatus int  // 0 → 200; otherwise the installation route status
	installNull   bool // 200 with a null id
	tokFailFirst  int  // first N installation-token mints → 401
	mintCount     int
	userOK        bool // GET /user: true → 200, false → 401
	userHitCount  int
	prStatus      int    // 0 → 200; otherwise the PR route status
	prRejectToken string // PR route 401s when this token is presented ("ALL" → any)
	reviewsTotal  int
	approveStatus int // 0 → 200
	graphqlMode   string
	graphqlCalls  int
	retryAfter    string // set on every response when non-empty
	slow          time.Duration
}

// fakeGitHub emulates the GitHub endpoints C4 calls (A-51: unit tests against
// a base-URL fake). It records every request for assertions and verifies App
// JWT signatures with the test public key.
type fakeGitHub struct {
	srv *httptest.Server
	pub *rsa.PublicKey
	rep errorReporter

	mu   sync.Mutex
	kn   fakeKnobs
	reqs []recordedRequest
}

type recordedRequest struct {
	method string
	path   string
	auth   string
	body   string
}

func newFakeGitHub(t *testing.T, pub *rsa.PublicKey) *fakeGitHub {
	t.Helper()
	f := &fakeGitHub{pub: pub, rep: t}
	wrap := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			f.mu.Lock()
			ra := f.kn.retryAfter
			slow := f.kn.slow
			f.mu.Unlock()
			w.Header().Set("X-GitHub-Request-Id", "FAKE-REQ-1")
			if slow > 0 {
				time.Sleep(slow)
			}
			if ra != "" {
				w.Header().Set("Retry-After", ra)
			}
			h(w, r)
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /app", wrap(f.app))
	mux.HandleFunc("POST /app/installations/{id}/access_tokens", wrap(f.mintToken))
	mux.HandleFunc("GET /repos/{owner}/{repo}/installation", wrap(f.installation))
	mux.HandleFunc("GET /user", wrap(f.user))
	mux.HandleFunc("POST /login/oauth/access_token", f.oauthToken)
	mux.HandleFunc("GET /repos/{owner}/{repo}/pulls/{number}", wrap(f.pull))
	mux.HandleFunc("GET /repos/{owner}/{repo}/pulls/{number}/reviews", wrap(f.reviewsList))
	mux.HandleFunc("POST /repos/{owner}/{repo}/pulls/{number}/reviews", wrap(f.reviewsCreate))
	mux.HandleFunc("POST /graphql", wrap(f.graphql))
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

// set mutates the knobs (race-safe).
func (f *fakeGitHub) set(fn func(k *fakeKnobs)) {
	f.mu.Lock()
	fn(&f.kn)
	f.mu.Unlock()
}

// mintCount returns the installation-token mint counter.
func (f *fakeGitHub) mintCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.kn.mintCount
}

// graphqlCallCount returns the GraphQL call counter.
func (f *fakeGitHub) graphqlCallCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.kn.graphqlCalls
}

// userHitCount returns the GET /user hit counter.
func (f *fakeGitHub) userHitCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.kn.userHitCount
}

func (f *fakeGitHub) record(r *http.Request, body string) {
	f.mu.Lock()
	f.reqs = append(f.reqs, recordedRequest{method: r.Method, path: r.URL.Path, auth: strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), body: body})
	f.mu.Unlock()
}

// requests returns a copy of the recorded requests filtered by path
// ("" → all).
func (f *fakeGitHub) requests(path string) []recordedRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []recordedRequest
	for _, r := range f.reqs {
		if path == "" || r.path == path {
			out = append(out, r)
		}
	}
	return out
}

// checkAppJWT validates a presented App JWT (header, iss, signature) and
// writes 401 on failure. Failures here are normal API outcomes (the test
// decides whether a 401 was expected), so the fake does not report them.
func (f *fakeGitHub) checkAppJWT(w http.ResponseWriter, r *http.Request) bool {
	tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		http.Error(w, `{"message":"Bad credentials"}`, http.StatusUnauthorized)
		return false
	}
	hdr, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		http.Error(w, `{"message":"Bad credentials"}`, http.StatusUnauthorized)
		return false
	}
	var h struct {
		Alg string
	}
	if json.Unmarshal(hdr, &h) != nil || h.Alg != "RS256" {
		http.Error(w, `{"message":"Bad credentials"}`, http.StatusUnauthorized)
		return false
	}
	claimsJSON, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		http.Error(w, `{"message":"Bad credentials"}`, http.StatusUnauthorized)
		return false
	}
	var claims struct {
		Iss json.Number
	}
	if json.Unmarshal(claimsJSON, &claims) != nil || claims.Iss.String() != "6169938" {
		http.Error(w, `{"message":"Bad credentials"}`, http.StatusUnauthorized)
		return false
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		http.Error(w, `{"message":"Bad credentials"}`, http.StatusUnauthorized)
		return false
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(f.pub, crypto.SHA256, digest[:], sig); err != nil {
		http.Error(w, `{"message":"Bad credentials"}`, http.StatusUnauthorized)
		return false
	}
	return true
}

// requireInstallToken accepts only an issued installation token (ghs_test_*).
func (f *fakeGitHub) requireInstallToken(w http.ResponseWriter, r *http.Request) bool {
	if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ghs_test_") {
		f.rep.Errorf("route %s: expected an installation token, got auth %q", r.URL.Path, r.Header.Get("Authorization"))
		http.Error(w, `{"message":"Bad credentials"}`, http.StatusUnauthorized)
		return false
	}
	return true
}

func (f *fakeGitHub) app(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.record(r, string(body))
	if !f.checkAppJWT(w, r) {
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = fmt.Fprint(w, `{"id":6169938,"slug":"autopen-fake","client_id":"9999999"}`)
}

func (f *fakeGitHub) mintToken(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.record(r, string(body))
	if !f.checkAppJWT(w, r) {
		return
	}
	f.mu.Lock()
	f.kn.mintCount++
	n := f.kn.mintCount
	fail := n <= f.kn.tokFailFirst
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if fail {
		http.Error(w, `{"message":"Bad credentials"}`, http.StatusUnauthorized)
		return
	}
	w.WriteHeader(http.StatusCreated)
	_, _ = fmt.Fprintf(w, `{"token":"ghs_test_%d","expires_at":"2026-12-12T00:00:00Z"}`, n)
}

func (f *fakeGitHub) installation(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.record(r, string(body))
	if !f.checkAppJWT(w, r) {
		return
	}
	f.mu.Lock()
	status := f.kn.installStatus
	nullID := f.kn.installNull
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if status == 0 {
		status = http.StatusOK
	}
	if status == http.StatusOK {
		if nullID {
			_, _ = fmt.Fprint(w, `{"id":null,"client_id":"9999999","account":{"login":"gigawhat","id":1088644}}`)
		} else {
			_, _ = fmt.Fprint(w, `{"id":191724994,"client_id":"9999999","account":{"login":"gigawhat","id":1088644}}`)
		}
		return
	}
	http.Error(w, `{"message":"Not Found"}`, status)
}

func (f *fakeGitHub) user(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.record(r, string(body))
	f.mu.Lock()
	f.kn.userHitCount++
	ok := f.kn.userOK
	f.mu.Unlock()
	if r.Header.Get("Authorization") == "" {
		f.rep.Errorf("route /user: missing Authorization header")
	}
	w.Header().Set("Content-Type", "application/json")
	if ok {
		_, _ = fmt.Fprint(w, `{"login":"alice","id":1001,"type":"User"}`)
		return
	}
	http.Error(w, `{"message":"Bad credentials"}`, http.StatusUnauthorized)
}

func (f *fakeGitHub) oauthToken(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.record(r, string(body))
	if strings.Contains(r.URL.RawQuery, "client_secret") {
		f.rep.Errorf("oauth token exchange: client secret must not appear in the URL")
	}
	kv, err := url.ParseQuery(string(body))
	if err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	wantRedirect := "https://autopen.example.com/login/callback"
	w.Header().Set("Content-Type", "application/x-www-form-urlencoded")
	switch {
	case kv.Get("code") == "good-code" && kv.Get("redirect_uri") == wantRedirect:
		if kv.Get("client_id") != "test-client-id" || kv.Get("client_secret") != "test-client-secret" {
			f.rep.Errorf("oauth token exchange: wrong client credentials (id %q)", kv.Get("client_id"))
		}
		_, _ = fmt.Fprint(w, "access_token=user-token-123&token_type=bearer&scope=read+user")
	case kv.Get("code") == "good-code-json":
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"access_token":"user-token-json","token_type":"bearer"}`)
	default:
		_, _ = fmt.Fprint(w, "error=redirect_uri_mismatch&error_description=The+redirect_uri+MUST+match+the+registered+callback+URL&error_uri=https%3A%2F%2Fdocs.github.com%2F")
	}
}

func (f *fakeGitHub) pull(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.record(r, string(body))
	f.mu.Lock()
	status := f.kn.prStatus
	reject := f.kn.prRejectToken
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if status == 0 {
		status = http.StatusOK
	}
	if reject != "" && (reject == "ALL" || r.Header.Get("Authorization") == "Bearer "+reject) {
		http.Error(w, `{"message":"Bad credentials"}`, http.StatusUnauthorized)
		return
	}
	if status == http.StatusOK {
		_, _ = fmt.Fprint(w, `{"number":7,"title":"Fix bug","state":"open","draft":false,"user":{"login":"gigawhat","id":1088644},"head":{"sha":"353cbb768b081f963302ca61b0fd359a45a64f37","ref":"fix"},"html_url":"https://github.com/gigawhat/repo/pull/7"}`)
		return
	}
	http.Error(w, `{"message":"Not Found"}`, status)
}

func (f *fakeGitHub) reviewsList(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.record(r, string(body))
	if !f.requireInstallToken(w, r) {
		return
	}
	f.mu.Lock()
	total := f.kn.reviewsTotal
	f.mu.Unlock()
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	const perPage = 100
	start := (page - 1) * perPage
	var items []map[string]any
	for i := start; i < start+perPage && i < total; i++ {
		items = append(items, map[string]any{
			"id":           1000 + i,
			"state":        "APPROVED",
			"user":         map[string]any{"login": "autopen-fake[bot]", "type": "Bot"},
			"commit_id":    "353cbb768b081f963302ca61b0fd359a45a64f37",
			"body":         fmt.Sprintf("body-%d", i),
			"html_url":     fmt.Sprintf("https://github.com/gigawhat/repo/pull/7#pullrequestreview-%d", 1000+i),
			"submitted_at": "2026-12-11T16:12:50Z",
		})
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(items)
}

func (f *fakeGitHub) reviewsCreate(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.record(r, string(body))
	if !f.requireInstallToken(w, r) {
		return
	}
	f.mu.Lock()
	status := f.kn.approveStatus
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if status == 0 {
		status = http.StatusOK
	}
	if status != http.StatusOK {
		http.Error(w, `{"message":"No matching pull request found"}`, status)
		return
	}
	_, _ = fmt.Fprint(w, `{"id":6302140980,"state":"APPROVED","user":{"login":"autopen-fake[bot]","type":"Bot"},"commit_id":"353cbb768b081f963302ca61b0fd359a45a64f37","html_url":"https://github.com/gigawhat/repo/pull/7#pullrequestreview-6302140980","submitted_at":"2026-12-11T16:12:50Z"}`)
}

func (f *fakeGitHub) graphql(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.record(r, string(body))
	if !f.requireInstallToken(w, r) {
		return
	}
	f.mu.Lock()
	f.kn.graphqlCalls++
	mode := f.kn.graphqlMode
	calls := f.kn.graphqlCalls
	f.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	switch mode {
	case "err500":
		http.Error(w, `{"message":"boom"}`, http.StatusInternalServerError)
	case "err200":
		_, _ = fmt.Fprint(w, `{"errors":[{"message":"Field 'installation' doesn't exist on type 'Repository'.","locations":[{"line":1,"column":1}]}]}`)
	default:
		login := "gigawhat"
		if vars := graphqlVars(string(body)); vars != nil {
			if l, ok := vars["login"].(string); ok && l != "" {
				login = l
			}
		}
		switch mode {
		case "null":
			_, _ = fmt.Fprint(w, `{"data":{"repository":null}}`)
		case "miss":
			_, _ = fmt.Fprint(w, `{"data":{"repository":{"collaborators":{"totalCount":0,"edges":[],"pageInfo":{"hasNextPage":false,"endCursor":""}}}}}`)
		case "truncated":
			_, _ = fmt.Fprintf(w, `{"data":{"repository":{"collaborators":{"totalCount":1000,"edges":[{"node":{"login":%q,"databaseId":1088644},"permission":"WRITE"}],"pageInfo":{"hasNextPage":true,"endCursor":"cursor-%d"}}}}}`, login, calls)
		default: // "hit"
			_, _ = fmt.Fprintf(w, `{"data":{"repository":{"collaborators":{"totalCount":1,"edges":[{"node":{"login":%q,"databaseId":1088644},"permission":"WRITE"}],"pageInfo":{"hasNextPage":false,"endCursor":"cursor-1"}}}}}`, login)
		}
	}
}

func graphqlQueryText(body string) string {
	var in struct {
		Query string `json:"query"`
	}
	_ = json.Unmarshal([]byte(body), &in)
	return in.Query
}

func graphqlVars(body string) map[string]any {
	var in struct {
		Variables map[string]any `json:"variables"`
	}
	if json.Unmarshal([]byte(body), &in) != nil {
		return nil
	}
	return in.Variables
}

// newTestClient wires a Client against the fake (A-51 base-URL seam).
func newTestClient(t *testing.T, f *fakeGitHub, keyPEM []byte) *Client {
	t.Helper()
	u, err := url.Parse(f.srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	return New(config.Config{
		GitHubAppID:         6169938,
		GitHubAppPrivateKey: keyPEM,
		GitHubClientID:      "test-client-id",
		GitHubClientSecret:  "test-client-secret",
		GitHubAPIBase:       f.srv.URL,
		GitHubWebHost:       "http://" + u.Host,
		GitHubGraphQLURL:    f.srv.URL + "/graphql",
		PublicBaseURL:       "https://autopen.example.com/",
	})
}

func testCtx() context.Context {
	return context.Background()
}

// decodeB64 decodes a base64url segment, failing the test on error.
func decodeB64(t *testing.T, s string) []byte {
	t.Helper()
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		t.Fatalf("base64url decode: %v", err)
	}
	return b
}

// mustJSON unmarshals into v, failing the test on error.
func mustJSON(t *testing.T, b []byte, v any) {
	t.Helper()
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
}
