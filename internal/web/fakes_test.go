// Copyright 2026 The autopen Authors
// SPDX-License-Identifier: Apache-2.0

// C13 full-stack integration harness (REQ-53, A-51): a TLS fake GitHub that
// serves the real GitHub REST + GraphQL + OAuth endpoints the lifecycle and
// the login flow touch, wired to the REAL config/session/githubapp/policy/
// audit/ratelimit/web. The response shapes are grounded in C1's real-capture
// fixtures under test/fixtures (read-only — collision rule 4); per-test values
// are overlaid in memory without touching the fixture files. The fake is a
// _test file, so no production hook exists (A-31) and no C8 file is touched.
package web

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"forgejo.tailf3731.ts.net/gigawhat/autopen/internal/audit"
	"forgejo.tailf3731.ts.net/gigawhat/autopen/internal/config"
	"forgejo.tailf3731.ts.net/gigawhat/autopen/internal/githubapp"
	"forgejo.tailf3731.ts.net/gigawhat/autopen/internal/ratelimit"
	"forgejo.tailf3731.ts.net/gigawhat/autopen/internal/session"

	"github.com/prometheus/client_golang/prometheus"
)

// fixtureDir is C1's real-capture fixtures, read-only from this package.
const fixtureDir = "../../test/fixtures"

// fixtureEnv is the C1 envelope: {fixture, captured_at, captured_by, auth,
// request, status, body, note}. Only the response the fake needs is kept.
type fixtureEnv struct {
	Fixture string          `json:"fixture"`
	Status  int             `json:"status"`
	Body    json.RawMessage `json:"body"`
}

// loadFixtures reads every test/fixtures/*.json into a map keyed by the file
// stem. The files are never written (collision rule 4); a content gap is a
// spike delta, not something this fake invents.
func loadFixtures(t *testing.T, dir string) map[string]fixtureEnv {
	t.Helper()
	names, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		t.Fatalf("glob fixtures: %v", err)
	}
	if len(names) == 0 {
		t.Fatalf("no fixtures found in %s", dir)
	}
	m := make(map[string]fixtureEnv, len(names))
	for _, n := range names {
		stem := strings.TrimSuffix(filepath.Base(n), ".json")
		raw, err := os.ReadFile(n)
		if err != nil {
			t.Fatalf("read fixture %s: %v", stem, err)
		}
		var env fixtureEnv
		if err := json.Unmarshal(raw, &env); err != nil {
			t.Fatalf("parse fixture %s: %v", stem, err)
		}
		m[stem] = env
	}
	return m
}

// reviewSpec is one review the fake's GET .../pulls/{n}/reviews serves. The
// list shape is templated from the reviews-list-rest fixture; the dynamic
// fields (commit, author, body) come from the spec so ClassifyPrior sees
// exactly the reviews the test asks for.
type reviewSpec struct {
	id       int64
	commitID string
	body     string
	login    string
	userType string
}

// scen parameterizes the fake per test. Every lifecycle-relevant fact the C4
// client reads is a field here, so a test flips exactly the step it targets.
type scen struct {
	owner string
	repo  string

	// GET /repos/{o}/{r}/installation (App JWT)
	installStatus int
	installID     int64

	// GET /user (user token)
	userStatus int
	userLogin  string
	userID     int64

	// GET /app (App JWT)
	appSlug string

	// GET /repos/{o}/{r}/pulls/{n} (installation token)
	prStatus   int
	prNumber   int
	prTitle    string
	prState    string
	prDraft    bool
	prAuthor   string
	prAuthorID int64
	prHead     string

	// POST /graphql (App JWT) — the login-filtered collaborators lookup.
	// Permission "" means the requester is absent (not a collaborator).
	collabPermission string
	collabNext       bool // hasNextPage true on every page → the A-12 10-page cap

	// GET .../pulls/{n}/reviews (installation token)
	reviews []reviewSpec

	// POST .../pulls/{n}/reviews (installation token)
	approveStatus   int
	approveRetrySec int

	// POST /app/installations/{id}/access_tokens — the installation token the
	// fake issues (content gap: C1 captured none).
	installToken string

	// OAuth (public)
	oauthToken  string
	oauthError  string
	oauthCancel bool // authorize 302s with error=access_denied
}

// happyScen is the APPROVED journey: installed, open PR, author=requester,
// write access, no prior approval, no cooldown. Tests start here and flip the
// one step they exercise.
func happyScen() scen {
	return scen{
		owner: "owner", repo: "repo",
		installStatus: http.StatusOK, installID: 777,
		userStatus: http.StatusOK, userLogin: "alice", userID: 42,
		appSlug:  "autopen",
		prStatus: http.StatusOK, prNumber: 42, prTitle: "Fix billing",
		prState: "open", prDraft: false, prAuthor: "alice", prAuthorID: 42,
		prHead:           integHeadSHA,
		collabPermission: "ADMIN",
		approveStatus:    http.StatusCreated,
		installToken:     integInstallToken,
		oauthToken:       integUserToken,
	}
}

// ghCall is one recorded GitHub-side call (method, path, body, auth) for the
// exact-approval-call assertions and the no-secrets scan.
type ghCall struct {
	method string
	path   string
	query  string
	body   string
	auth   string
}

// fakeGitHub is the TLS fake (A-51). One scenario per test; the single TLS
// server serves all three surfaces because a host-only GITHUB_API_BASE makes
// the derived web host and GraphQL URL collapse onto its origin.
type fakeGitHub struct {
	t        *testing.T
	srv      *httptest.Server
	fixtures map[string]fixtureEnv
	mu       sync.Mutex
	scn      scen
	rec      []ghCall
	// callbackURL is the web server's /login/callback; set after the web
	// server starts (only the login flow uses it).
	callbackURL string
}

func newFakeGitHub(t *testing.T) *fakeGitHub {
	t.Helper()
	f := &fakeGitHub{t: t, fixtures: loadFixtures(t, fixtureDir), scn: happyScen()}
	f.srv = httptest.NewTLSServer(f.mux())
	t.Cleanup(f.srv.Close)
	return f
}

// url is the A-16 base (and, for a non-api.github.com host, the web host):
// https://127.0.0.1:port, host-only so the client routes root-relative.
func (f *fakeGitHub) url() string { return f.srv.URL }

// cert is the server's self-signed leaf; the trust helpers pin it.
func (f *fakeGitHub) cert() *x509.Certificate { return f.srv.Certificate() }

func (f *fakeGitHub) set(sc scen) {
	f.mu.Lock()
	f.scn = sc
	f.mu.Unlock()
}

func (f *fakeGitHub) snapshot() scen {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.scn
}

// calls returns a copy of the recorded GitHub-side calls.
func (f *fakeGitHub) calls() []ghCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]ghCall(nil), f.rec...)
}

// callsFor filters recorded calls by method and a request-path suffix.
func (f *fakeGitHub) callsFor(method, pathSuffix string) []ghCall {
	var out []ghCall
	for _, c := range f.calls() {
		if c.method == method && strings.HasSuffix(c.path, pathSuffix) {
			out = append(out, c)
		}
	}
	return out
}

// lastBody returns the request body of the most recent matching call.
func (f *fakeGitHub) lastBody(method, pathSuffix string) string {
	list := f.callsFor(method, pathSuffix)
	if len(list) == 0 {
		return ""
	}
	return list[len(list)-1].body
}

func (f *fakeGitHub) record(r *http.Request) string {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.rec = append(f.rec, ghCall{method: r.Method, path: r.URL.Path, query: r.URL.RawQuery, body: string(body), auth: r.Header.Get("Authorization")})
	f.mu.Unlock()
	return string(body)
}

// body returns a fixture's response body, or null when the fixture is absent.
func (f *fakeGitHub) body(name string) []byte {
	env, ok := f.fixtures[name]
	if !ok {
		return []byte("null")
	}
	return env.Body
}

func (f *fakeGitHub) writeJSON(w http.ResponseWriter, status int, raw []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(raw)
}

// mux routes the real GitHub surfaces the lifecycle and login flow touch.
func (f *fakeGitHub) mux() *http.ServeMux {
	m := http.NewServeMux()
	m.HandleFunc("POST /login/oauth/access_token", f.oauthToken)
	m.HandleFunc("GET /login/oauth/authorize", f.oauthAuthorize)
	m.HandleFunc("POST /app/user-access-tokens", f.userAccessTokens404)
	m.HandleFunc("GET /user", f.user)
	m.HandleFunc("GET /app", f.app)
	m.HandleFunc("POST /app/installations/{id}/access_tokens", f.accessTokens)
	m.HandleFunc("/repos/", f.repos)
	m.HandleFunc("POST /graphql", f.serveGraphQL)
	m.HandleFunc("GET /graphql", f.serveGraphQL)
	m.HandleFunc("/", f.notFound)
	return m
}

func (f *fakeGitHub) notFound(w http.ResponseWriter, r *http.Request) {
	f.record(r)
	f.writeJSON(w, http.StatusNotFound, []byte(`{"message":"Not Found"}`))
}

// repos dispatches the /repos/{o}/{r}/… subtree (installation, pulls,
// reviews) on method and path tail.
func (f *fakeGitHub) repos(w http.ResponseWriter, r *http.Request) {
	f.record(r)
	seg := strings.Split(strings.TrimPrefix(r.URL.Path, "/repos/"), "/")
	if len(seg) < 2 {
		f.notFound(w, r)
		return
	}
	rest := seg[2:]
	switch {
	case len(rest) == 1 && rest[0] == "installation" && r.Method == http.MethodGet:
		f.serveInstallation(w)
	case len(rest) == 2 && rest[0] == "pulls" && r.Method == http.MethodGet:
		f.servePull(w)
	case len(rest) == 3 && rest[0] == "pulls" && rest[2] == "reviews" && r.Method == http.MethodGet:
		f.serveReviews(w)
	case len(rest) == 3 && rest[0] == "pulls" && rest[2] == "reviews" && r.Method == http.MethodPost:
		f.serveApprove(w, r)
	default:
		f.writeJSON(w, http.StatusNotFound, []byte(`{"message":"Not Found"}`))
	}
}

// serveInstallation: installation-not-found on 404 (found=false); otherwise
// the found fixture overlaid with the test's installation id.
func (f *fakeGitHub) serveInstallation(w http.ResponseWriter) {
	s := f.snapshot()
	if s.installStatus == http.StatusNotFound {
		f.writeJSON(w, http.StatusNotFound, f.body("installation-not-found"))
		return
	}
	f.writeJSON(w, s.installStatus, overlayObj(f.body("installation-found"), map[string]any{"id": s.installID}))
}

// serveUser: GET /user is a content gap — C1 captured no fixture for it — so
// the minimal real-GitHub shape the client reads (login + id) is served.
// A 401 signals a revoked token (C4 maps it to ErrTokenInvalid).
func (f *fakeGitHub) user(w http.ResponseWriter, r *http.Request) {
	f.record(r)
	s := f.snapshot()
	if s.userStatus == http.StatusUnauthorized {
		f.writeJSON(w, http.StatusUnauthorized, []byte(`{"message":"Bad credentials"}`))
		return
	}
	raw, _ := json.Marshal(map[string]any{"login": s.userLogin, "id": s.userID})
	f.writeJSON(w, s.userStatus, raw)
}

// serveApp returns the app-object fixture with the slug overlaid (C4 reads
// only the slug, per request).
func (f *fakeGitHub) app(w http.ResponseWriter, r *http.Request) {
	f.record(r)
	s := f.snapshot()
	f.writeJSON(w, http.StatusOK, overlayObj(f.body("app-object"), map[string]any{"slug": s.appSlug}))
}

// serveAccessTokens: the POST /app/installations/{id}/access_tokens response
// is a content gap (C1 captured none); serve the minimal shape C4 reads.
func (f *fakeGitHub) accessTokens(w http.ResponseWriter, r *http.Request) {
	f.record(r)
	s := f.snapshot()
	raw, _ := json.Marshal(map[string]any{"token": s.installToken})
	f.writeJSON(w, http.StatusOK, raw)
}

// userAccessTokens404: the PRD's /app/user-access-tokens endpoint is absent
// on real GitHub (spike A-1); the fake 404s it faithfully.
func (f *fakeGitHub) userAccessTokens404(w http.ResponseWriter, r *http.Request) {
	f.record(r)
	f.writeJSON(w, http.StatusNotFound, []byte(`{"message":"Not Found"}`))
}

// servePull serves the pull fixture (open PR) with the lifecycle's step-4
// facts overlaid, or a 404 for PR_NOT_OPEN.
func (f *fakeGitHub) servePull(w http.ResponseWriter) {
	s := f.snapshot()
	if s.prStatus == http.StatusNotFound {
		f.writeJSON(w, http.StatusNotFound, []byte(`{"message":"Not Found"}`))
		return
	}
	if s.prStatus == http.StatusInternalServerError {
		h := w.Header()
		h.Set("X-GitHub-Request-Id", "integ-req-500")
		f.writeJSON(w, http.StatusInternalServerError, []byte(`{"message":"Internal Server Error"}`))
		return
	}
	f.writeJSON(w, s.prStatus, overlayObj(f.body("pull-pr5-before-approve"), map[string]any{
		"number":     s.prNumber,
		"title":      s.prTitle,
		"state":      s.prState,
		"draft":      s.prDraft,
		"user.login": s.prAuthor,
		"user.id":    s.prAuthorID,
		"head.sha":   s.prHead,
		"html_url":   s.owner + "/" + s.repo, // replaced by the caller below
	}))
}

// serveReviews lists the scenario's reviews, templated from the
// reviews-list-rest fixture's first element.
func (f *fakeGitHub) serveReviews(w http.ResponseWriter) {
	s := f.snapshot()
	tpl := map[string]any{}
	if body := f.body("reviews-list-rest"); len(body) > 0 {
		var arr []map[string]any
		if err := json.Unmarshal(body, &arr); err == nil && len(arr) > 0 {
			tpl = arr[0]
		}
	}
	out := make([]any, 0, len(s.reviews))
	for i, rs := range s.reviews {
		v := copyMap(tpl)
		v["id"] = rs.id
		v["commit_id"] = rs.commitID
		v["body"] = rs.body
		v["html_url"] = "https://github.example/owner/repo/pull/42#pullreview-" + strconv.FormatInt(rs.id, 10)
		_ = i
		u, _ := v["user"].(map[string]any)
		if u == nil {
			u = map[string]any{}
			v["user"] = u
		}
		u["login"] = rs.login
		u["type"] = rs.userType
		out = append(out, v)
	}
	raw, _ := json.Marshal(out)
	f.writeJSON(w, http.StatusOK, raw)
}

// serveApprove serves the review-approve-app fixture (201) or the scenario's
// error status. The request was already recorded by the repos dispatcher
// (which owns the body read), so no re-record here.
func (f *fakeGitHub) serveApprove(w http.ResponseWriter, r *http.Request) {
	s := f.snapshot()
	switch s.approveStatus {
	case http.StatusNotFound:
		f.writeJSON(w, http.StatusNotFound, []byte(`{"message":"Not Found"}`))
	case http.StatusUnprocessableEntity:
		f.writeJSON(w, http.StatusUnprocessableEntity, []byte(`{"message":"The PR's head changed"}`))
	case http.StatusTooManyRequests:
		w.Header().Set("Retry-After", strconv.Itoa(s.approveRetrySec))
		f.writeJSON(w, http.StatusTooManyRequests, []byte(`{"message":"You have exceeded a secondary rate limit"}`))
	case http.StatusInternalServerError:
		f.writeJSON(w, http.StatusInternalServerError, []byte(`{"message":"Internal Server Error"}`))
	default:
		f.writeJSON(w, s.approveStatus, overlayObj(f.body("review-approve-app"), map[string]any{"html_url": "https://github.example/owner/repo/pull/42#pullreview-77"}))
	}
}

// serveGraphQL answers the collaborator lookup (the lifecycle's only GraphQL
// call) and, defensively, the A-3 installation-field error.
func (f *fakeGitHub) serveGraphQL(w http.ResponseWriter, r *http.Request) {
	body := f.record(r)
	s := f.snapshot()
	// A-3 defensive path: the Repository.installation GraphQL field does not
	// exist (spike); the fake rejects it with the recorded schema error.
	if strings.Contains(body, "installation") {
		f.writeJSON(w, http.StatusOK, f.body("graphql-installation-field-error"))
		return
	}
	edges := []any{}
	if s.collabPermission != "" || s.collabNext {
		edges = append(edges, map[string]any{
			"node":       map[string]any{"login": s.userLogin, "databaseId": s.userID},
			"permission": strings.ToUpper(s.collabPermission),
		})
	}
	var base map[string]any
	_ = json.Unmarshal(f.body("collaborator-graphql"), &base)
	if base == nil {
		base = map[string]any{}
	}
	conn := map[string]any{
		"totalCount": len(edges),
		"pageInfo":   map[string]any{"hasNextPage": s.collabNext, "endCursor": ""},
		"edges":      edges,
	}
	base["data"] = map[string]any{"repository": map[string]any{"collaborators": conn}}
	raw, _ := json.Marshal(base)
	f.writeJSON(w, http.StatusOK, raw)
}

// oauthToken serves the access-token exchange (JSON, per C4's parser).
func (f *fakeGitHub) oauthToken(w http.ResponseWriter, r *http.Request) {
	form, err := url.ParseQuery(f.record(r))
	if err != nil || form.Get("redirect_uri") != f.callbackURL {
		f.writeJSON(w, http.StatusBadRequest, []byte(`{"error":"redirect_uri_mismatch"}`))
		return
	}
	s := f.snapshot()
	if s.oauthError != "" {
		raw, _ := json.Marshal(map[string]any{"error": s.oauthError, "error_description": "the code was invalid"})
		f.writeJSON(w, http.StatusOK, raw)
		return
	}
	raw, _ := json.Marshal(map[string]any{"access_token": s.oauthToken, "token_type": "bearer"})
	f.writeJSON(w, http.StatusOK, raw)
}

// oauthAuthorize echoes ?state and 302s to the web callback with a code, or
// to a cancel (error=access_denied) when the scenario requests it. The state
// is re-emitted via url.Values.Encode so its base64 (+ / =) survives the
// redirect exactly as the real GitHub authorize redirect would carry it.
func (f *fakeGitHub) oauthAuthorize(w http.ResponseWriter, r *http.Request) {
	f.record(r)
	s := f.snapshot()
	q := "/login/callback"
	if f.callbackURL != "" {
		q = f.callbackURL
	}
	vals := url.Values{"state": {r.URL.Query().Get("state")}}
	if s.oauthCancel {
		vals.Set("error", "access_denied")
	} else {
		vals.Set("code", "integ-code")
	}
	http.Redirect(w, r, q+"?"+vals.Encode(), http.StatusFound)
}

// overlayObj deep-merges patch (dot-path keys nest) onto the fixture object
// and re-marshals it, so the response keeps the fixture's real shape with the
// test's values.
func overlayObj(base []byte, patch map[string]any) []byte {
	var m map[string]any
	if len(base) > 0 {
		_ = json.Unmarshal(base, &m)
	}
	if m == nil {
		m = map[string]any{}
	}
	for k, v := range patch {
		if i := strings.LastIndexByte(k, '.'); i >= 0 {
			cur := m
			parts := strings.Split(k, ".")
			for _, p := range parts[:len(parts)-1] {
				next, ok := cur[p].(map[string]any)
				if !ok {
					next = map[string]any{}
					cur[p] = next
				}
				cur = next
			}
			cur[parts[len(parts)-1]] = v
		} else {
			m[k] = v
		}
	}
	raw, _ := json.Marshal(m)
	return raw
}

func copyMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// trustDefaultTransport points the process-global HTTP transport at the given
// certs (the TLS fakes' self-signed leaves) and restores it on cleanup. It
// must run before githubapp.New, whose base transport clones
// http.DefaultTransport. Package tests run sequentially (no t.Parallel), so
// the swap is safe and the restore leaves C8's plain-HTTP tests untouched.
func trustDefaultTransport(t *testing.T, certs ...*x509.Certificate) {
	t.Helper()
	pool := x509.NewCertPool()
	for _, c := range certs {
		pool.AppendCertsFromPEM(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.Raw}))
	}
	orig := http.DefaultTransport
	http.DefaultTransport = &http.Transport{
		TLSClientConfig:     &tls.Config{RootCAs: pool},
		TLSHandshakeTimeout: 10 * time.Second,
		MaxIdleConnsPerHost: 8,
	}
	t.Cleanup(func() { http.DefaultTransport = orig })
}

// appKeyPEM generates a fresh RSA App private key (the real C2-validated PEM
// shape) so no secret-looking constant is committed to the test.
func appKeyPEM(t *testing.T) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate app key: %v", err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))
}

// integOpt controls the config the integration stack loads from env.
type integOpt struct {
	requireAuthor bool
	allowDrafts   bool
	denyDrafts    bool // explicitly ALLOW_DRAFTS=false (C2 defaults true)
	userPerHour   int
	repoPerHour   int
}

// integStack is the fully-wired real stack (REQ-53): config.Load + a real
// githubapp client + ratelimit + audit + web.New, all against the TLS fake,
// plus a TLS test client that drives the web server.
type integStack struct {
	t      *testing.T
	gh     *fakeGitHub
	web    *httptest.Server
	client *http.Client
	cfg    config.Config
	key    []byte
	logs   *bytes.Buffer
	rl     *ratelimit.Limiter
	shut   *bool
	reg    *prometheus.Registry
}

// newIntegStack builds the stack. GitHubAPIBase points at the fake, so every
// GitHub call and the OAuth redirect route through it (A-51). The audit and
// the per-request warn logs all land in logs (slog default), for the no-
// secrets assertion.
func newIntegStack(t *testing.T, scn scen, opt integOpt) *integStack {
	t.Helper()
	gh := newFakeGitHub(t)
	sc := happyScen()
	// Apply the requested scenario on top of the happy defaults so tests can
	// flip one field without re-spelling the rest.
	sc.owner, sc.repo = scn.owner, scn.repo
	if scn.installStatus != 0 {
		sc.installStatus = scn.installStatus
	}
	sc.installID = scn.installID
	sc.userStatus = scn.userStatus
	sc.userLogin, sc.userID = scn.userLogin, scn.userID
	sc.appSlug = scn.appSlug
	sc.prStatus, sc.prNumber, sc.prTitle = scn.prStatus, scn.prNumber, scn.prTitle
	sc.prState, sc.prDraft = scn.prState, scn.prDraft
	sc.prAuthor, sc.prAuthorID, sc.prHead = scn.prAuthor, scn.prAuthorID, scn.prHead
	sc.collabPermission, sc.collabNext = scn.collabPermission, scn.collabNext
	sc.reviews = scn.reviews
	sc.approveStatus, sc.approveRetrySec = scn.approveStatus, scn.approveRetrySec
	sc.oauthToken, sc.oauthError, sc.oauthCancel = scn.oauthToken, scn.oauthError, scn.oauthCancel
	gh.set(sc)

	web := httptest.NewUnstartedServer(nil)
	t.Cleanup(web.Close)
	publicBase := "https://" + web.Listener.Addr().String()
	gh.callbackURL = publicBase + "/login/callback"

	// Real config from env (C2). The fake URL is host-only https, which
	// Load accepts and derives the web host + GraphQL URL from.
	t.Setenv("GITHUB_APP_ID", "6169938")
	t.Setenv("GITHUB_APP_PRIVATE_KEY", appKeyPEM(t))
	t.Setenv("GITHUB_API_BASE", gh.url())
	t.Setenv("GITHUB_CLIENT_ID", "Iv1.integ")
	t.Setenv("GITHUB_CLIENT_SECRET", integClientSecret)
	t.Setenv("PUBLIC_BASE_URL", publicBase)
	t.Setenv("SESSION_KEY", sessionKeyB64)
	if opt.requireAuthor {
		t.Setenv("REQUIRE_AUTHOR", "true")
	}
	if opt.allowDrafts {
		t.Setenv("ALLOW_DRAFTS", "true")
	} else if opt.denyDrafts {
		t.Setenv("ALLOW_DRAFTS", "false")
	}
	if opt.userPerHour > 0 {
		t.Setenv("RATE_USER_PER_HOUR", strconv.Itoa(opt.userPerHour))
	}
	if opt.repoPerHour > 0 {
		t.Setenv("RATE_REPO_PER_HOUR", strconv.Itoa(opt.repoPerHour))
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}

	trustDefaultTransport(t, gh.cert())
	ghClient := githubapp.New(cfg)

	userPerHour, repoPerHour := cfg.RateUserPerHour, cfg.RateRepoPerHour
	if opt.userPerHour > 0 {
		userPerHour = opt.userPerHour
	}
	if opt.repoPerHour > 0 {
		repoPerHour = opt.repoPerHour
	}
	rl := ratelimit.New(userPerHour, repoPerHour)

	logs := &bytes.Buffer{}
	logger := slog.New(slog.NewJSONHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	slog.SetDefault(logger)
	t.Cleanup(func() { slog.SetDefault(slog.Default()) })

	shut := false
	reg := prometheus.NewRegistry()
	web.Config.Handler = New(cfg, ghClient, rl, audit.NewEmitter(logger), reg, func() bool { return shut })
	web.StartTLS()

	client, err := newTestClient(web.Certificate(), gh.cert())
	if err != nil {
		t.Fatalf("build test client: %v", err)
	}

	return &integStack{
		t: t, gh: gh, web: web, client: client, cfg: cfg,
		key: cfg.SessionKey, logs: logs, rl: rl, shut: &shut, reg: reg,
	}
}

// newTestClient builds a client that trusts the web + fake certs, keeps a
// cookie jar across hosts, and stops at the last response so tests can
// inspect each redirect hop.
func newTestClient(certs ...*x509.Certificate) (*http.Client, error) {
	pool := x509.NewCertPool()
	for _, c := range certs {
		pool.AppendCertsFromPEM(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.Raw}))
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}
	return &http.Client{
		Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}, TLSHandshakeTimeout: 10 * time.Second},
		Jar:       jar,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
		Timeout: 30 * time.Second,
	}, nil
}

// webURL is the web server origin (https://127.0.0.1:port).
func (s *integStack) webURL() string { return s.web.URL }

// prURL builds the canonical PR URL the form submits, on the configured web
// (GitHub) host — the host ParsePRURL must match.
func (s *integStack) prURL(owner, repo string, n int) string {
	return s.cfg.GitHubWebHost + "/" + owner + "/" + repo + "/pull/" + strconv.Itoa(n)
}

// prURLFor builds the canonical PR URL for a scenario.
func (s *integStack) prURLFor(sc scen) string { return s.prURL(sc.owner, sc.repo, sc.prNumber) }

// integReason is a valid reason (≥10 runes) shared by the tests.
const integReason = "hotfix for the billing crash"

// cookieRecorder is a minimal ResponseWriter that captures Set-Cookie for
// direct session construction (the fast path for the 10-code tests).
type cookieRecorder struct {
	h    http.Header
	code int
	body []byte
}

func (r *cookieRecorder) Header() http.Header {
	if r.h == nil {
		r.h = make(http.Header)
	}
	return r.h
}
func (r *cookieRecorder) Write(b []byte) (int, error) {
	r.body = append(r.body, b...)
	return len(b), nil
}
func (r *cookieRecorder) WriteHeader(code int) { r.code = code }

func (r *cookieRecorder) cookies() []*http.Cookie {
	var out []*http.Cookie
	for _, line := range r.h["Set-Cookie"] {
		first := line
		if i := strings.IndexByte(line, ';'); i >= 0 {
			first = line[:i]
		}
		i := strings.IndexByte(first, '=')
		if i < 0 {
			continue
		}
		out = append(out, &http.Cookie{Name: strings.TrimSpace(first[:i]), Value: first[i+1:]})
	}
	return out
}

// sessionCookie builds a session directly (session.New + the test key) and
// returns its cookie value and CSRF token — the fast, deterministic path for
// driving POST /requests without the login flow.
func (s *integStack) sessionCookie(login string, id int64, token string) (value, csrf string) {
	t := s.t
	sess, err := session.New(login, id, token, s.key)
	if err != nil {
		t.Fatalf("session.New: %v", err)
	}
	rec := &cookieRecorder{}
	sess.Set(rec)
	for _, c := range rec.cookies() {
		if c.Name == session.SessionCookieName {
			value = c.Value
		}
	}
	csrf = sess.CSRF
	return value, csrf
}

// integUserToken is the user OAuth token the fake issues; the session is
// sealed with it and VerifyUser echoes the scenario's identity from it.
const integUserToken = "ghs_integ_user_token"

// integInstallToken is the installation token the fake issues.
const integInstallToken = "ghs_integ_install_token"

// integClientSecret is the OAuth client secret (a fake secret the no-secrets
// assertion must never find in the logs).
const integClientSecret = "integ-client-secret"

// sessionKeyRaw is the 32-byte SESSION_KEY; sessionKeyB64 is its base64 form
// (the C2 value). The no-secrets assertion forbids both in the logs.
var sessionKeyRaw = []byte{0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x77, 0x88, 0x99, 0xa0, 0xb1, 0xc2, 0xd3, 0xe4, 0xf5, 0x06, 0x17, 0x28, 0x39, 0x4a, 0x5b, 0x6c, 0x7d, 0x8e, 0x9f, 0xa8, 0xb9, 0xca, 0xdb, 0xec, 0xfd, 0xfe}

// sessionKeyB64 is the base64 encoding of sessionKeyRaw — the value C2 reads.
var sessionKeyB64 = base64.StdEncoding.EncodeToString(sessionKeyRaw)

// integHeadSHA is a 40-hex head SHA shared by the tests.
const integHeadSHA = "353cbb768b081f963302ca61b0fd359a45a64f37"
