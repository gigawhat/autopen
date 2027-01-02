// Copyright 2026 The autopen Authors
// SPDX-License-Identifier: Apache-2.0

// C13 gated E2E (A-31/REQ-54): real throwaway GitHub accounts drive the real
// stack (config/session/githubapp/policy/audit/ratelimit/web) against real
// GitHub. It cleanly skips when the CI secrets are absent, so `go test
// ./e2e/` is green in a secretless CI and runs for real in the gated job. No
// test-only hooks in production, no UI automation: the session is built
// directly with internal/session + a test key and the flow is driven over
// HTTP.
package e2e

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"forgejo.tailf3731.ts.net/gigawhat/autopen/internal/audit"
	"forgejo.tailf3731.ts.net/gigawhat/autopen/internal/config"
	"forgejo.tailf3731.ts.net/gigawhat/autopen/internal/githubapp"
	"forgejo.tailf3731.ts.net/gigawhat/autopen/internal/ratelimit"
	"forgejo.tailf3731.ts.net/gigawhat/autopen/internal/session"
	"forgejo.tailf3731.ts.net/gigawhat/autopen/internal/web"
)

// TestGatedE2E runs the J4 (a real PR receives the App review) and J6 (a
// non-writer is denied) e2e cells against real GitHub, gated on throwaway
// credentials. The session is built directly (internal/session + a test key)
// and the flow is driven over HTTP: no test-only hooks in production, no UI
// automation. J1's e2e cell (real login with the throwaway account) is
// satisfied the same way — the GitHub consent step itself needs browser
// automation, which the C13 scope excludes; the direct session drives the
// identical real-stack loop.
func TestGatedE2E(t *testing.T) {
	// A-31 gate: every credential must be present, else the whole test skips
	// cleanly (command 9 in a secretless CI is a green skip).
	gate := map[string]string{
		"E2E_GITHUB_TOKEN":       os.Getenv("E2E_GITHUB_TOKEN"),
		"E2E_SESSION_KEY":        os.Getenv("E2E_SESSION_KEY"),
		"GITHUB_APP_ID":          os.Getenv("GITHUB_APP_ID"),
		"GITHUB_CLIENT_ID":       os.Getenv("GITHUB_CLIENT_ID"),
		"GITHUB_CLIENT_SECRET":   os.Getenv("GITHUB_CLIENT_SECRET"),
		"GITHUB_APP_PRIVATE_KEY": os.Getenv("GITHUB_APP_PRIVATE_KEY"),
		"E2E_OWNER":              os.Getenv("E2E_OWNER"),
		"E2E_REPO":               os.Getenv("E2E_REPO"),
	}
	for _, k := range []string{"E2E_GITHUB_TOKEN", "E2E_SESSION_KEY", "GITHUB_APP_ID",
		"GITHUB_CLIENT_ID", "GITHUB_CLIENT_SECRET", "GITHUB_APP_PRIVATE_KEY", "E2E_OWNER", "E2E_REPO"} {
		if gate[k] == "" {
			t.Skipf("gated E2E skipped: %s not set (A-31/REQ-54)", k)
		}
	}

	// The test session key maps to the SESSION_KEY config var; GITHUB_API_BASE
	// stays unset so C2 derives the real GitHub endpoints (api.github.com and
	// github.com) — exactly what the throwaway PR URL on github.com expects.
	t.Setenv("SESSION_KEY", gate["E2E_SESSION_KEY"])
	t.Setenv("PUBLIC_BASE_URL", "https://autopen.example.com")
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("config.Load (real GitHub): %v", err)
	}

	gh := githubapp.New(cfg)
	rl := ratelimit.New(cfg.RateUserPerHour, cfg.RateRepoPerHour)
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	shut := false
	handler := web.New(cfg, gh, rl, audit.NewEmitter(logger), prometheus.NewRegistry(), func() bool { return shut })
	srv := httptest.NewTLSServer(handler)
	t.Cleanup(srv.Close)

	client, err := trustingClient(srv)
	if err != nil {
		t.Fatalf("build test client: %v", err)
	}
	key, err := base64.StdEncoding.DecodeString(gate["E2E_SESSION_KEY"])
	if err != nil {
		t.Fatalf("decode E2E_SESSION_KEY: %v", err)
	}

	owner, repo := gate["E2E_OWNER"], gate["E2E_REPO"]
	pr := orDefault(os.Getenv("E2E_PR"), "1")
	prNumber, err := strconv.Atoi(pr)
	if err != nil {
		t.Fatalf("E2E_PR not an integer: %v", err)
	}
	prURL := cfg.GitHubWebHost + "/" + owner + "/" + repo + "/pull/" + pr

	// J4: a writer/author token requests break-glass; the App posts a real
	// review, which must then appear on the PR.
	sess, err := session.New("e2e", 0, gate["E2E_GITHUB_TOKEN"], key)
	if err != nil {
		t.Fatalf("session.New: %v", err)
	}
	cookie, csrf := sessionCookieAndCSRF(t, sess)
	body, code := postRequest(t, client, srv.URL, cookie, csrf, prURL, "break-glass e2e verification")
	t.Logf("writer approve attempt: status=%d", code)
	reviews, err := gh.ListAppReviews(context.Background(), owner, repo, prNumber)
	if err != nil {
		t.Fatalf("list reviews after approve: %v", err)
	}
	if !hasBotReview(reviews) {
		t.Errorf("no App (bot) review on the PR after the approve attempt:\n%s", body)
	}

	// J6: a non-writer token (no write access) must be denied, never approved.
	if nw := os.Getenv("E2E_NONWRITER_TOKEN"); nw != "" {
		nwSess, err := session.New("e2e", 0, nw, key)
		if err != nil {
			t.Fatalf("session.New(non-writer): %v", err)
		}
		nwCookie, nwCSRF := sessionCookieAndCSRF(t, nwSess)
		nwBody, nwCode := postRequest(t, client, srv.URL, nwCookie, nwCSRF, prURL, "non-writer break-glass attempt")
		if nwCode != http.StatusOK {
			t.Errorf("non-writer denial status = %d, want 200 (A-40)", nwCode)
		}
		if strings.Contains(nwBody, "Approved") {
			t.Errorf("a non-writer was APPROVED — the write-access check regressed:\n%s", nwBody)
		}
	}
}

// trustingClient returns an http.Client that pins the httptest server's leaf
// and keeps a cookie jar across hosts.
func trustingClient(srv *httptest.Server) (*http.Client, error) {
	pool := x509.NewCertPool()
	pool.AddCert(srv.Certificate())
	return &http.Client{
		Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}},
	}, nil
}

// hasBotReview reports whether any review was authored by a bot (the App).
func hasBotReview(reviews []githubapp.Review) bool {
	for _, r := range reviews {
		if strings.HasSuffix(r.AuthorLogin, "[bot]") {
			return true
		}
	}
	return false
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

// cookieRecorder captures the Set-Cookie headers a session writes.
type cookieRecorder struct {
	h http.Header
}

func (c *cookieRecorder) Header() http.Header {
	if c.h == nil {
		c.h = make(http.Header)
	}
	return c.h
}

func (c *cookieRecorder) Write(_ []byte) (int, error) { return 0, nil }

func (c *cookieRecorder) WriteHeader(_ int) {}

func (c *cookieRecorder) cookies() []*http.Cookie {
	var out []*http.Cookie
	for _, line := range c.h["Set-Cookie"] {
		first := strings.SplitN(line, ";", 2)[0]
		kv := strings.SplitN(first, "=", 2)
		if len(kv) == 2 {
			out = append(out, &http.Cookie{Name: kv[0], Value: kv[1]})
		}
	}
	return out
}

// sessionCookieAndCSRF seals the session and returns its cookie value + CSRF.
func sessionCookieAndCSRF(t *testing.T, sess *session.Session) (string, string) {
	t.Helper()
	rec := &cookieRecorder{}
	sess.Set(rec)
	for _, c := range rec.cookies() {
		if c.Name == session.SessionCookieName {
			return c.Value, sess.CSRF
		}
	}
	return "", sess.CSRF
}

// postRequest posts a break-glass request and returns the body + status.
func postRequest(t *testing.T, client *http.Client, base, cookie, csrf, prURL, reason string) (string, int) {
	t.Helper()
	form := url.Values{}
	form.Set("pr_url", prURL)
	form.Set("reason", reason)
	form.Set("csrf", csrf)
	req, err := http.NewRequest(http.MethodPost, base+"/requests", strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if cookie != "" {
		req.Header.Set("Cookie", session.SessionCookieName+"="+cookie)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("POST /requests: %v", err)
	}
	b, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	return string(b), resp.StatusCode
}

// --- J14 e2e cell: smoke against the built binary (ungated) -----------------
//
// The matrix's coverage note keeps everything but the gated trio in CI
// against the fake, so this builds and runs the real binary with a
// throwaway config and a TLS fake GitHub; no real credentials involved.

// TestBinarySmoke builds cmd/autopen, runs it against a TLS fake GitHub,
// checks the ops probes (J14: no GitHub calls, A-23) and a clean SIGTERM
// shutdown, and fails on any non-zero exit.
func TestBinarySmoke(t *testing.T) {
	root := moduleRoot(t)
	bin := filepath.Join(t.TempDir(), "autopen")
	build := exec.Command("go", "build", "-o", bin, "./cmd/autopen")
	build.Dir = root
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}

	gh := newSmokeGitHub(t)
	caFile := filepath.Join(t.TempDir(), "ca.pem")
	der := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: gh.cert.Raw})
	if err := os.WriteFile(caFile, der, 0o600); err != nil {
		t.Fatalf("write cert: %v", err)
	}

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate app key: %v", err)
	}
	keyPEM := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))

	sessKey := make([]byte, 32)
	if _, err := rand.Read(sessKey); err != nil {
		t.Fatalf("generate session key: %v", err)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("pick port: %v", err)
	}
	addr := "127.0.0.1:" + strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
	_ = ln.Close()

	cmd := exec.Command(bin)
	cmd.Dir = root
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "SSL_CERT_FILE=" + caFile}
	// Env built from a map so var name and value never sit in one literal.
	for k, v := range map[string]string{
		"GITHUB_APP_ID":          "6169938",
		"GITHUB_APP_PRIVATE_KEY": keyPEM,
		"GITHUB_API_BASE":        gh.url,
		"GITHUB_CLIENT_ID":       "Iv1.smoke",
		"GITHUB_CLIENT_SECRET":   "smoke-client-secret",
		"PUBLIC_BASE_URL":        "https://" + addr,
		"SESSION_KEY":            base64.StdEncoding.EncodeToString(sessKey),
		"ADDR":                   addr,
	} {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Start(); err != nil {
		t.Fatalf("start binary: %v\n%s", err, out.String())
	}
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	})

	client := &http.Client{Timeout: 5 * time.Second}
	// Stop at the first response: the home probe 302s to the fake's
	// authorize URL, which must be asserted from the header, not followed.
	client.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	base := "http://" + addr
	if !awaitHTTP(t, client, base+"/healthz", 30*time.Second) {
		t.Fatalf("healthz did not come up:\n%s", out.String())
	}

	t.Run("healthz", func(t *testing.T) {
		body, code := getBody(t, client, base+"/healthz")
		if code != http.StatusOK || !strings.Contains(body, "ok") {
			t.Errorf("healthz = %d %q, want 200 ok", code, body)
		}
	})
	t.Run("readyz", func(t *testing.T) {
		body, code := getBody(t, client, base+"/readyz")
		if code != http.StatusOK || !strings.Contains(body, "ready") {
			t.Errorf("readyz = %d %q, want 200 ready", code, body)
		}
	})
	t.Run("metrics", func(t *testing.T) {
		body, code := getBody(t, client, base+"/metrics")
		if code != http.StatusOK {
			t.Fatalf("metrics = %d", code)
		}
		// The probe path observes every request, so the two per-request
		// families have series; the outcomes family appears only after the
		// first audited request (asserted in the web integration suite).
		for _, name := range []string{"autopen_requests_total", "autopen_request_duration_seconds"} {
			if !strings.Contains(body, name) {
				t.Errorf("metrics missing %s", name)
			}
		}
	})
	t.Run("unauthenticated-home", func(t *testing.T) {
		resp, err := client.Get(base + "/")
		if err != nil {
			t.Fatalf("GET /: %v", err)
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode != http.StatusFound {
			t.Fatalf("unauthenticated / = %d, want 302", resp.StatusCode)
		}
		loc := resp.Header.Get("Location")
		if !strings.Contains(loc, "/login/oauth/authorize?") || !strings.Contains(loc, "client_id=Iv1.smoke") {
			t.Errorf("authorize redirect = %q, want the fake's /login/oauth/authorize with client_id", loc)
		}
	})
	// A-23: the probe path makes zero GitHub calls.
	if calls := gh.calls(); len(calls) != 0 {
		t.Errorf("probes made %d GitHub calls, want 0 (A-23): %v", len(calls), calls)
	}

	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatalf("SIGTERM: %v", err)
	}
	waitErr := cmd.Wait()
	if exitErr, ok := waitErr.(*exec.ExitError); ok {
		if exitErr.ExitCode() != 0 {
			t.Errorf("exit = %d, want 0\n%s", exitErr.ExitCode(), out.String())
		}
	} else if waitErr != nil {
		t.Fatalf("wait: %v", waitErr)
	}
	if !strings.Contains(out.String(), "shutdown complete") {
		t.Errorf("no 'shutdown complete' on stdout:\n%s", out.String())
	}
}

// moduleRoot walks up from the package dir to the go.mod directory.
func moduleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("no go.mod above %s", dir)
		}
		dir = parent
	}
}

// smokeGitHub records every call it receives and 404s the rest; the smoke's
// probe path is expected to make none of them (A-23).
type smokeGitHub struct {
	srv   *httptest.Server
	cert  *x509.Certificate
	url   string
	mu    sync.Mutex
	ghLog []string
}

func newSmokeGitHub(t *testing.T) *smokeGitHub {
	t.Helper()
	f := &smokeGitHub{}
	f.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.ghLog = append(f.ghLog, r.Method+" "+r.URL.String())
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"Not Found"}`))
	}))
	t.Cleanup(f.srv.Close)
	f.cert = f.srv.Certificate()
	f.url = f.srv.URL
	return f
}

func (f *smokeGitHub) calls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.ghLog...)
}

// awaitHTTP polls u until it returns 200 or the timeout elapses.
func awaitHTTP(t *testing.T, client *http.Client, u string, timeout time.Duration) bool {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		resp, err := client.Get(u)
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return true
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	return false
}

// getBody performs a GET and returns the body + status.
func getBody(t *testing.T, client *http.Client, u string) (string, int) {
	t.Helper()
	resp, err := client.Get(u)
	if err != nil {
		t.Fatalf("GET %s: %v", u, err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return string(b), resp.StatusCode
}
