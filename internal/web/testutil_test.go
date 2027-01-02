// Copyright 2026 The autopen Authors
// SPDX-License-Identifier: Apache-2.0

package web

// Test fixtures shared by the web unit tests: a GitHub emulator (REST +
// GraphQL + OAuth) that the real githubapp.Client runs against (A-51: test
// base URLs work), and a wiring helper for the C8 handler.

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/prometheus/client_golang/prometheus"

	"forgejo.tailf3731.ts.net/gigawhat/autopen/internal/audit"
	"forgejo.tailf3731.ts.net/gigawhat/autopen/internal/config"
	"forgejo.tailf3731.ts.net/gigawhat/autopen/internal/githubapp"
	"forgejo.tailf3731.ts.net/gigawhat/autopen/internal/ratelimit"
	"forgejo.tailf3731.ts.net/gigawhat/autopen/internal/session"
)

// testAppKeyPEM is a throwaway RSA key generated once per test process
// (a fixture; never a real App key).
var testAppKeyPEM = sync.OnceValue(func() string {
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		panic(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(k)}))
})()

// testKey is the 32-byte SESSION_KEY for tests.
func testKey() []byte {
	return []byte("0123456789abcdef0123456789abcdef")
}

// headSHA40 is a well-formed 40-hex head SHA for fixtures.
var headSHA40 = strings.Repeat("a1", 20)

// ghReview is the emulator's review fixture shape.
type ghReview struct {
	id       int64
	commitID string
	body     string
	login    string
	userType string
}

// ghEmulator emulates the GitHub endpoints the lifecycle touches: REST
// (installation, tokens, user, PR, reviews, app) + GraphQL (collaborators)
// + OAuth (token exchange). Every field is per-test overridable.
type ghEmulator struct {
	mu sync.Mutex

	calls int // every request served (any surface)

	userStatus    int
	userLogin     string
	userID        int64
	installStatus int
	installID     int64
	prStatus      int
	prTitle       string
	prState       string
	prDraft       bool
	prAuthor      string
	prAuthorID    int64
	prHead        string

	collabStatus     int
	collabPermission string // "" = requester absent
	collabNext       bool   // hasNextPage (→ the A-12 truncation)

	reviews       []ghReview
	reviewsStatus int

	approveStatus int
	approveURL    string
	approveBody   string // captured CreateReview JSON body

	retryAfterSecs int // sent as Retry-After on failed REST responses

	appSlug     string
	oauthStatus int
	oauthToken  string
	oauthError  string
}

// newEmulator returns a happy-path emulator: installed, open non-draft PR
// authored by the verified user with write access, no prior reviews,
// approve succeeds.
func newEmulator() *ghEmulator {
	return &ghEmulator{
		userStatus: 200, userLogin: "alice", userID: 42,
		installStatus: 200, installID: 777,
		prStatus: 200, prTitle: "Fix billing", prState: "open",
		prAuthor: "alice", prAuthorID: 42, prHead: headSHA40,
		collabStatus: 200, collabPermission: "WRITE",
		reviewsStatus: 200,
		approveStatus: 201, approveURL: "https://github.com/owner/repo/pull/42#pullreview-77",
		appSlug:     "autopen",
		oauthStatus: 200, oauthToken: "ghs_test_user_token",
	}
}

var (
	reInstall = regexp.MustCompile(`^/api/v3/repos/([^/]+)/([^/]+)/installation$`)
	reTokens  = regexp.MustCompile(`^/api/v3/app/installations/\d+/access_tokens$`)
	rePull    = regexp.MustCompile(`^/api/v3/repos/([^/]+)/([^/]+)/pulls/(\d+)$`)
	reReviews = regexp.MustCompile(`^/api/v3/repos/([^/]+)/([^/]+)/pulls/(\d+)/reviews$`)
)

// serve implements the emulator's routes.
func (g *ghEmulator) serve(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	g.calls++
	defer g.mu.Unlock()

	p := r.URL.Path
	switch {
	case p == "/graphql":
		g.serveGraphQL(w)
	case p == "/login/oauth/access_token":
		g.serveOAuth(w)
	case strings.HasPrefix(p, "/api/v3/"):
		g.serveREST(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (g *ghEmulator) serveREST(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	writeJSON := func(status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		if status != http.StatusOK && status != http.StatusCreated && g.retryAfterSecs > 0 {
			w.Header().Set("Retry-After", itoa(int64(g.retryAfterSecs)))
		}
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}

	if m := reInstall.FindStringSubmatch(p); m != nil {
		if g.installStatus != http.StatusOK {
			writeJSON(g.installStatus, map[string]string{"message": "Not Found"})
			return
		}
		writeJSON(http.StatusOK, map[string]int64{"id": g.installID})
		return
	}
	if reTokens.MatchString(p) {
		writeJSON(http.StatusOK, map[string]string{"token": "ghs_test_install_token"})
		return
	}
	if p == "/api/v3/user" {
		if g.userStatus != http.StatusOK {
			writeJSON(g.userStatus, map[string]string{"message": "Bad credentials"})
			return
		}
		writeJSON(http.StatusOK, map[string]any{"login": g.userLogin, "id": g.userID})
		return
	}
	if p == "/api/v3/app" {
		writeJSON(http.StatusOK, map[string]string{"slug": g.appSlug})
		return
	}
	if m := rePull.FindStringSubmatch(p); m != nil {
		if g.prStatus != http.StatusOK {
			writeJSON(g.prStatus, map[string]string{"message": "Not Found"})
			return
		}
		n, _ := parsePathInt(m[3])
		writeJSON(http.StatusOK, map[string]any{
			"number":   n,
			"title":    g.prTitle,
			"state":    g.prState,
			"draft":    g.prDraft,
			"user":     map[string]any{"login": g.prAuthor, "id": g.prAuthorID},
			"head":     map[string]string{"sha": g.prHead},
			"html_url": "https://github.com/" + m[1] + "/" + m[2] + "/pull/" + m[3],
		})
		return
	}
	if m := reReviews.FindStringSubmatch(p); m != nil {
		if r.Method == http.MethodGet {
			if g.reviewsStatus != http.StatusOK {
				writeJSON(g.reviewsStatus, map[string]string{"message": "Not Found"})
				return
			}
			items := make([]map[string]any, 0, len(g.reviews))
			for _, rv := range g.reviews {
				items = append(items, map[string]any{
					"id":        rv.id,
					"commit_id": rv.commitID,
					"body":      rv.body,
					"user":      map[string]string{"login": rv.login, "type": rv.userType},
					"html_url":  "https://github.com/" + m[1] + "/" + m[2] + "/pull/" + m[3] + "#pullreview-" + itoa(rv.id),
				})
			}
			writeJSON(http.StatusOK, items)
			return
		}
		// POST: create the review; capture the body for assertions.
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		g.approveBody = mustJSON(body)
		if g.approveStatus != http.StatusCreated && g.approveStatus != http.StatusOK {
			writeJSON(g.approveStatus, map[string]string{"message": "Out of date"})
			return
		}
		writeJSON(g.approveStatus, map[string]any{"id": 77, "html_url": g.approveURL})
		return
	}
	http.NotFound(w, r)
}

func (g *ghEmulator) serveGraphQL(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(g.collabStatus)
	collab := map[string]any{
		"totalCount": 0,
		"pageInfo":   map[string]any{"hasNextPage": g.collabNext, "endCursor": "cursor"},
		"edges":      []any{},
	}
	if g.collabPermission != "" {
		collab["edges"] = []any{map[string]any{
			"node":       map[string]any{"login": g.userLogin, "databaseId": g.userID},
			"permission": g.collabPermission,
		}}
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{
		"repository": map[string]any{"collaborators": collab},
	}})
}

func (g *ghEmulator) serveOAuth(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(g.oauthStatus)
	if g.oauthError != "" {
		_ = json.NewEncoder(w).Encode(map[string]string{"error": g.oauthError, "error_description": g.oauthError})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"access_token": g.oauthToken})
}

func parsePathInt(s string) (int, error) {
	return strconv.Atoi(s)
}

// itoa formats a small non-negative integer (fixture html_url only).
func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

// mustJSON renders v as compact JSON for captured-body assertions.
func mustJSON(v any) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}

// testServer wires the C8 handler to an emulator with fresh dependencies.
type testServer struct {
	h        http.Handler
	audit    *bytes.Buffer // captured audit lines
	key      []byte
	reg      *prometheus.Registry
	shutDown *bool
}

// newTestServer builds a C8 handler against the emulator. cfg carries the
// endpoint URLs (the test server for REST/GraphQL/OAuth) — everything else
// is test-defaulted.
func newTestServer(t *testing.T, em *ghEmulator, cfg config.Config, userPerHour, repoPerHour int) *testServer {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(em.serve))
	t.Cleanup(ts.Close)

	cfg.GitHubAPIBase = ts.URL + "/api/v3"
	cfg.GitHubGraphQLURL = ts.URL + "/graphql"
	if cfg.GitHubWebHost == "" {
		// Left empty: point the OAuth endpoints at the emulator.
		cfg.GitHubWebHost = ts.URL
	}
	cfg.GitHubClientID = "Iv1.test"
	cfg.GitHubClientSecret = "test-secret"
	cfg.GitHubAppID = 12345
	cfg.GitHubAppPrivateKey = []byte(testAppKeyPEM)
	cfg.SessionKey = testKey()

	key := testKey()
	auditBuf := new(bytes.Buffer)
	// The emitter's logger writes into auditBuf; the middleware logger is
	// discarded.
	auditLogger := slog.New(slog.NewJSONHandler(auditBuf, nil))
	emitter := audit.NewEmitter(auditLogger)

	shut := false
	tsv := &testServer{
		audit:    auditBuf,
		key:      key,
		reg:      prometheus.NewRegistry(),
		shutDown: &shut,
	}
	tsv.h = New(cfg, githubapp.New(cfg), ratelimit.New(userPerHour, repoPerHour),
		emitter, tsv.reg, func() bool { return *tsv.shutDown })
	return tsv
}

// do issues a request against the handler.
func (ts *testServer) do(t *testing.T, method, target, body string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, r)
	if body != "" {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	for _, c := range cookies {
		if c != nil {
			req.AddCookie(c)
		}
	}
	rec := httptest.NewRecorder()
	ts.h.ServeHTTP(rec, req)
	return rec
}

// sessionCookie seals a session and returns it as an http.Cookie.
func sessionCookie(t *testing.T, login string, id int64, token string, key []byte) *http.Cookie {
	t.Helper()
	sess, err := session.New(login, id, token, key)
	if err != nil {
		t.Fatalf("session.New: %v", err)
	}
	rec := httptest.NewRecorder()
	sess.Set(rec)
	for _, c := range rec.Result().Cookies() {
		if c.Name == session.SessionCookieName {
			return c
		}
	}
	t.Fatal("no session cookie set")
	return nil
}

// stateCookieFor seals an OAuth state cookie the way the home route does;
// its value is the ?state value the callback must present (REQ-37).
func stateCookieFor(t *testing.T, key []byte) *http.Cookie {
	t.Helper()
	raw, err := session.NewState(key)
	if err != nil {
		t.Fatalf("session.NewState: %v", err)
	}
	return &http.Cookie{Name: session.StateCookieName, Value: raw}
}

// newSessionFixture returns a session and its sealed cookie sharing one
// CSRF token, for POST /requests tests.
func newSessionFixture(t *testing.T, login string, id int64, token string, key []byte) (*session.Session, *http.Cookie) {
	t.Helper()
	sess, err := session.New(login, id, token, key)
	if err != nil {
		t.Fatalf("session.New: %v", err)
	}
	rec := httptest.NewRecorder()
	sess.Set(rec)
	for _, c := range rec.Result().Cookies() {
		if c.Name == session.SessionCookieName {
			return sess, c
		}
	}
	t.Fatal("no session cookie set")
	return nil, nil
}

// requestForm is the POST /requests form body with the session CSRF.
func requestForm(sess *session.Session, prURL, reason string) string {
	q := url.Values{}
	q.Set("pr_url", prURL)
	q.Set("reason", reason)
	q.Set("csrf", sess.CSRF)
	return q.Encode()
}

// auditEvents decodes the captured audit lines into JSON objects. It reads
// a snapshot of the buffer (the buffer is the process-wide audit sink for
// the test; scanning it in place would drain it for later assertions).
func (ts *testServer) auditEvents(t *testing.T) []map[string]any {
	t.Helper()
	var out []map[string]any
	sc := bufio.NewScanner(bytes.NewReader(ts.audit.Bytes()))
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		var m map[string]any
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			t.Fatalf("audit line is not JSON: %v: %q", err, sc.Text())
		}
		if m["msg"] == "break_glass" {
			out = append(out, m)
		}
	}
	return out
}

// checkAudit asserts the single-event invariant and returns the last
// break_glass event. wantCount is the number of lines the path must
// produce (1 on every audited terminal path, 0 on the three no-audit
// cases).
func (ts *testServer) checkAudit(t *testing.T, wantCount int) map[string]any {
	t.Helper()
	evs := ts.auditEvents(t)
	if len(evs) != wantCount {
		t.Fatalf("audit lines = %d, want %d: %s", len(evs), wantCount, ts.audit.String())
	}
	if wantCount == 0 {
		return nil
	}
	return evs[len(evs)-1]
}

// validConfig is a config that passes config.Valid() (for /readyz): the
// public-GitHub shape with a parseable key.
func validConfig() config.Config {
	return config.Config{
		GitHubAppID:           12345,
		GitHubAppPrivateKey:   []byte(testAppKeyPEM),
		GitHubClientID:        "Iv1.test",
		GitHubClientSecret:    "test-secret",
		GitHubAPIBase:         "https://api.github.com",
		GitHubWebHost:         "https://github.com",
		GitHubGraphQLURL:      "https://api.github.com/graphql",
		PublicBaseURL:         "https://autopen.example.com",
		SessionKey:            testKey(),
		PermissionAffiliation: "direct",
		AllowDrafts:           true,
		RateUserPerHour:       5,
		RateRepoPerHour:       20,
		Addr:                  ":8080",
		LogLevel:              "info",
	}
}

// lifecycleConfig is validConfig with the PR URL host the lifecycle tests
// parse against (ParsePRURL requires https + exact host match; the client
// endpoints are overridden to the emulator by newTestServer).
func lifecycleConfig() config.Config {
	cfg := validConfig()
	cfg.GitHubWebHost = "https://gh.example"
	return cfg
}

// oauthConfig is lifecycleConfig with the web host left empty so
// newTestServer points the OAuth endpoints at the emulator.
func oauthConfig() config.Config {
	cfg := lifecycleConfig()
	cfg.GitHubWebHost = ""
	return cfg
}

// checkHeaders asserts the pinned A-33 security headers and the A-20
// request id are present on the response.
func checkHeaders(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	h := rec.Header()
	if got := h.Get("Content-Security-Policy"); got != csp {
		t.Errorf("Content-Security-Policy = %q, want %q", got, csp)
	}
	if got := h.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
	}
	if got := h.Get("Referrer-Policy"); got != "no-referrer" {
		t.Errorf("Referrer-Policy = %q, want no-referrer", got)
	}
	id := h.Get("X-Request-Id")
	if len(id) != 32 {
		t.Fatalf("X-Request-Id = %q, want 32 hex chars", id)
	}
	for _, c := range id {
		if !strings.Contains("0123456789abcdef", string(c)) {
			t.Fatalf("X-Request-Id = %q contains non-hex %q", id, c)
		}
	}
}

// assertNoInlineAssets asserts A-33/REQ-21: no inline script or style in
// any rendered page.
func assertNoInlineAssets(t *testing.T, body string) {
	t.Helper()
	lower := strings.ToLower(body)
	if strings.Contains(lower, "<script") {
		t.Errorf("page contains an inline <script>")
	}
	if strings.Contains(lower, "<style") {
		t.Errorf("page contains an inline <style>")
	}
}

// assertEscaped asserts html/template auto-escaping of a raw text fragment
// (REQ-20/C11): the raw markup must be entity-escaped, never live.
func assertEscaped(t *testing.T, body, raw string) {
	t.Helper()
	if strings.Contains(body, raw) {
		t.Errorf("page contains unescaped %q", raw)
	}
	if !strings.Contains(body, htmlEscape(raw)) {
		t.Errorf("page does not contain the escaped form of %q", raw)
	}
}

// htmlEscape renders a string the way html/template does in a text node.
func htmlEscape(s string) string {
	return strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		`"`, "&#34;",
		"'", "&#39;",
	).Replace(s)
}
