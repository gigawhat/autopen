// Copyright 2026 The autopen Authors
// SPDX-License-Identifier: Apache-2.0

// Package githubapp is autopen's sole GitHub integration (PLAN.md C4). It owns
// all GitHub traffic — REST via google/go-github, GraphQL via
// shurcooL/githubv4, both against the A-16 endpoints derived from
// GITHUB_API_BASE (REQ-25) — and the mandated token lifecycles (A-25). It
// returns raw GitHub-shaped values; mapping to policy, rendering, rate
// limiting, and audit belong to C8/C5, and this package never imports
// internal/policy. The user token is used for GET /user only (REQ-2 identity
// invariant); source code is never fetched (REQ-20).
package githubapp

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/go-github/v93/github"
	"github.com/shurcooL/githubv4"

	"forgejo.tailf3731.ts.net/gigawhat/autopen/internal/config"
)

// User is the verified GitHub identity (REQ-2: the user token is identity-only).
type User struct {
	Login string
	ID    int64
}

// PR is the request-scoped pull-request state C8 maps to policy types.
type PR struct {
	Number  int
	Title   string
	State   string // "open" | "closed" | "merged"
	Draft   bool
	Author  User
	HeadSHA string // 40 hex
	URL     string // API-supplied HTML URL
}

// Review is one review on a PR. AuthorLogin/AuthorType carry the GitHub
// surface verbatim (REST: "<slug>[bot]" / "Bot") so C5 can match the App's own
// reviews (A-5); C4 performs no identity policy.
type Review struct {
	ID          int64
	AuthorLogin string
	AuthorType  string
	CommitID    string
	Body        string
	HTMLURL     string
	CreatedAt   time.Time
}

// APIError is a GitHub API failure with the request-level metadata C8 maps
// into the audit error_detail (REQ-33). Msg carries GitHub's error text
// (diagnostic; GitHub error bodies contain no secrets).
type APIError struct {
	Status     int           // 401/403/404/409/422/429/5xx
	RequestID  string        // X-GitHub-Request-Id (may be "")
	RetryAfter time.Duration // from Retry-After header (may be 0)
	Msg        string
}

func (e *APIError) Error() string {
	msg := e.Msg
	if msg == "" {
		msg = "no details"
	}
	s := fmt.Sprintf("github API error: HTTP %d: %s", e.Status, msg)
	if e.RequestID != "" {
		s += fmt.Sprintf(" (request id %s)", e.RequestID)
	}
	if e.RetryAfter > 0 {
		s += fmt.Sprintf(" (retry after %s)", e.RetryAfter)
	}
	return s
}

// Sentinel errors C8 maps to pinned outcomes.
var (
	// ErrTokenInvalid: the user token 401'd on GET /user (REQ-38).
	ErrTokenInvalid = errors.New("github user token rejected (401)")
	// ErrLookupTruncated: the collaborator lookup exhausted its 10-page cap
	// (A-12) without a definitive answer; fails closed.
	ErrLookupTruncated = errors.New("collaborator lookup truncated at 10-page cap")
)

// errInstallationGone: the installation vanished between step 3 and a later
// token-bearing call (a rare race). Kept distinct from a 404 so C8 cannot map
// it to PR_NOT_OPEN.
var errInstallationGone = errors.New("app installation no longer found for repository")

// Token lifecycles (A-25).
const (
	// installTokenTTL: GitHub tokens are valid 1 h; refresh before expiry.
	installTokenTTL = 55 * time.Minute
	// verifyTTL: the mandated 60 s GET /user cache.
	verifyTTL = 60 * time.Second
	// lookupPageCap: the A-12 collaborator pagination cap (10 x 100).
	lookupPageCap = 10
)

// Client is the shared GitHub endpoint. Safe for concurrent use: the only
// mutable state is the two A-25 caches guarded by mu (state whitelist,
// PLAN §In-service state); everything else is request-scoped.
type Client struct {
	cfg  config.Config
	http *http.Client

	rest *github.Client
	gql  *githubv4.Client

	key crypto.PrivateKey // parsed App key (RSA → RS256, ECDSA → ES256); nil if unparseable

	mu sync.Mutex
	// A-25 cache 1: installation ID → token, 55-min TTL.
	installTokens map[int64]tokenEntry
	// A-25 cache 2: hex(SHA-256(token)) → verified user, 60-s TTL. The raw
	// token never becomes a key (A-25).
	userVerifies map[string]verifyEntry
}

type tokenEntry struct {
	token    string
	issuedAt time.Time
}

type verifyEntry struct {
	user       User
	verifiedAt time.Time
}

// New builds the REST + GraphQL clients against the A-16 endpoints derived
// from cfg (test PEMs/base URLs work here, A-51). New cannot fail: cfg is
// C2-validated at startup, and key parse failures surface from AppJWT.
func New(cfg config.Config) *Client {
	transport := &authRoundTripper{next: http.DefaultTransport}
	hc := &http.Client{Transport: transport}

	apiBase := strings.TrimRight(cfg.GitHubAPIBase, "/") + "/"
	rest, err := github.NewClient(
		github.WithHTTPClient(hc),
		github.WithURLs(&apiBase, &apiBase),
	)
	if err != nil {
		// cfg is C2-validated; defensive fallback to the library default base.
		rest, _ = github.NewClient(github.WithHTTPClient(hc))
	}

	c := &Client{
		cfg:  cfg,
		http: hc,
		rest: rest,
		// NewEnterpriseClient is the constructor that accepts a custom URL
		// (NewClient hardcodes api.github.com); it is the A-16/A-51 seam for
		// both public GitHub and GHES.
		gql:           githubv4.NewEnterpriseClient(cfg.GitHubGraphQLURL, hc),
		installTokens: make(map[int64]tokenEntry),
		userVerifies:  make(map[string]verifyEntry),
	}
	if key, err := parseAppKey(cfg.GitHubAppPrivateKey); err == nil {
		c.key = key
	}
	return c
}

// parseAppKey accepts PKCS1/PKCS8/SEC1 PEM for RSA or ECDSA. GitHub signs App
// JWTs with RS256 for RSA keys; C2 validates RSA or ECDSA PEM, and an ECDSA
// key signs with ES256, so both work.
func parseAppKey(pemBytes []byte) (crypto.PrivateKey, error) {
	block, _ := pem.Decode(pemBytes)
	if block == nil {
		return nil, errors.New("GITHUB_APP_PRIVATE_KEY: not PEM-encoded")
	}
	if k, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return k, nil
	}
	if k, err := x509.ParseECPrivateKey(block.Bytes); err == nil {
		return k, nil
	}
	if k, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		switch k.(type) {
		case *rsa.PrivateKey, *ecdsa.PrivateKey:
			return k, nil
		}
	}
	return nil, errors.New("GITHUB_APP_PRIVATE_KEY: unsupported key type (expected RSA or ECDSA)")
}

// AppJWT mints a fresh App JWT (iss = App ID, 10-minute validity, pinned).
// No cache: the JWT is not one of the two A-25 states. iat is backdated 30 s
// so a host clock slightly ahead of GitHub's cannot invalidate the token
// (GitHub rejects JWTs whose iat is in the future or whose exp is more than
// 10 minutes out).
func (c *Client) AppJWT() (string, error) {
	switch key := c.key.(type) {
	case *rsa.PrivateKey:
		return signJWT("RS256", key, c.jwtClaims())
	case *ecdsa.PrivateKey:
		return signJWT("ES256", key, c.jwtClaims())
	default:
		return "", errors.New("GITHUB_APP_PRIVATE_KEY: no usable private key (expected an RSA or ECDSA PEM)")
	}
}

func (c *Client) jwtClaims() map[string]any {
	now := time.Now()
	return map[string]any{
		"iat": now.Add(-30 * time.Second).Unix(),
		"exp": now.Add(570 * time.Second).Unix(), // = iat + 600: the full 10-minute window
		"iss": c.cfg.GitHubAppID,
	}
}

func signJWT(alg string, key crypto.PrivateKey, claims map[string]any) (string, error) {
	header, err := json.Marshal(map[string]string{"alg": alg, "typ": "JWT"})
	if err != nil {
		return "", err
	}
	claimsJSON, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	payload := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(claimsJSON)
	digest := sha256.Sum256([]byte(payload))

	var sig []byte
	switch k := key.(type) {
	case *rsa.PrivateKey:
		sig, err = rsa.SignPKCS1v15(rand.Reader, k, crypto.SHA256, digest[:])
	case *ecdsa.PrivateKey:
		sig, err = ecdsa.SignASN1(rand.Reader, k, digest[:])
	default:
		return "", fmt.Errorf("unsupported key type %T", key)
	}
	if err != nil {
		return "", fmt.Errorf("signing App JWT: %w", err)
	}
	return payload + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

type ctxKey int

const (
	tokenKey ctxKey = iota // string: the credential for this request
	metaKey                // *respMeta: filled by authRoundTripper
)

// withToken marks ctx with the credential authRoundTripper attaches as
// "Authorization: Bearer <token>". Each GitHub call gets the token class it
// needs (App JWT, installation token, user token) without per-token clients.
func withToken(ctx context.Context, token string) context.Context {
	return context.WithValue(ctx, tokenKey, token)
}

// withMeta marks ctx with a respMeta that authRoundTripper fills after the
// response, so callers can surface error metadata both GitHub libraries drop.
func withMeta(ctx context.Context) context.Context {
	return context.WithValue(ctx, metaKey, &respMeta{})
}

func metaFrom(ctx context.Context) *respMeta {
	if m, ok := ctx.Value(metaKey).(*respMeta); ok {
		return m
	}
	return &respMeta{}
}

// respMeta carries the response metadata a failed call needs for APIError.
type respMeta struct {
	status     int
	requestID  string
	retryAfter time.Duration
	errBody    string
}

// authRoundTripper is the single HTTP transport for all GitHub traffic. It
// injects the per-request credential and captures error-response metadata
// (both libraries discard response headers on failure).
type authRoundTripper struct {
	next http.RoundTripper
}

func (a *authRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	if tok, ok := req.Context().Value(tokenKey).(string); ok && tok != "" {
		req = req.Clone(req.Context())
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := a.next.RoundTrip(req)
	if err != nil || resp == nil {
		return resp, err
	}
	if m, ok := req.Context().Value(metaKey).(*respMeta); ok {
		m.status = resp.StatusCode
		m.requestID = resp.Header.Get("X-GitHub-Request-Id")
		m.retryAfter = parseRetryAfter(resp.Header.Get("Retry-After"))
		if resp.StatusCode >= http.StatusMultipleChoices {
			// Buffer the error body for APIError.Msg, restore it for the
			// library to read, and close the network body so the connection
			// is handled normally.
			raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<10))
			_ = resp.Body.Close()
			resp.Body = io.NopCloser(bytes.NewReader(raw))
			resp.ContentLength = int64(len(raw))
			m.errBody = string(raw)
		}
	}
	return resp, nil
}

// parseRetryAfter understands both forms GitHub uses: an integer second
// count or an HTTP date.
func parseRetryAfter(v string) time.Duration {
	if v == "" {
		return 0
	}
	if secs, err := strconv.Atoi(v); err == nil {
		if secs <= 0 {
			return 0
		}
		return time.Duration(secs) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		if d := time.Until(t); d > 0 {
			return d
		}
	}
	return 0
}

// restErr converts a go-github failure into the package error contract:
// context death surfaces as-is (C8 maps the 25 s timeout, A-18); everything
// else becomes *APIError with the captured metadata.
func (c *Client) restErr(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	m := metaFrom(ctx)
	a := &APIError{Status: m.status, RequestID: m.requestID, RetryAfter: m.retryAfter}
	msg := ""
	var apiErr *github.ErrorResponse
	if errors.As(err, &apiErr) {
		msg = apiErr.Message
	}
	a.Msg = msg
	if a.Status == 0 {
		// No HTTP response was received (transport failure); 500 keeps
		// APIError's status domain (C8: any 5xx → api_error).
		a.Status = 500
		if a.Msg == "" {
			a.Msg = err.Error()
		}
		return a
	}
	if a.Msg == "" {
		a.Msg = err.Error()
	}
	// Rate-limit refinements: a real response already carries the right
	// status; a pre-flight short-circuit (no network call, e.g. a primary
	// limit latched from an earlier response) needs a synthesized one.
	var rateErr *github.RateLimitError
	if errors.As(err, &rateErr) {
		if a.Status == 0 || a.Status == 500 {
			a.Status = http.StatusForbidden
		}
		if reset := rateErr.Rate.Reset; !reset.IsZero() {
			if d := time.Until(reset.Time); d > 0 {
				a.RetryAfter = d
			}
		}
	}
	var abuseErr *github.AbuseRateLimitError
	if errors.As(err, &abuseErr) {
		if a.Status == 0 || a.Status == 500 {
			a.Status = http.StatusTooManyRequests
		}
		if abuseErr.RetryAfter != nil {
			a.RetryAfter = *abuseErr.RetryAfter
		}
	}
	return a
}

// gqlErr converts a githubv4 failure. HTTP non-200 keeps the real status; a
// 200 with GraphQL errors[] (schema/execution failure) is mapped to 400 so
// APIError's status stays in its 4xx/5xx domain (C8: api_error either way);
// a transport failure (no response) maps to 500.
func (c *Client) gqlErr(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	m := metaFrom(ctx)
	a := &APIError{Status: m.status, RequestID: m.requestID, RetryAfter: m.retryAfter, Msg: m.errBody}
	switch m.status {
	case 0:
		a.Status = 500
		a.Msg = err.Error()
	case http.StatusOK:
		a.Status = http.StatusBadRequest
		if a.Msg == "" {
			a.Msg = err.Error() // the first GraphQL error message
		}
	default:
		if a.Msg == "" {
			a.Msg = err.Error()
		}
	}
	return a
}

// tokenCall resolves the repo's installation (App JWT) and installation
// token, then runs fn with the token-bearing context. A 401 from fn
// invalidates the cached token, re-mints, and retries once (PLAN failure
// mapping: refresh once, retry once; still 401 → the error surfaces). A
// missing installation is errInstallationGone — never a 404 that C8 could
// read as PR_NOT_OPEN.
func (c *Client) tokenCall(ctx context.Context, owner, repo string, fn func(ctx context.Context) error) error {
	instID, found, err := c.InstallationID(ctx, owner, repo)
	if err != nil {
		return err
	}
	if !found {
		return errInstallationGone
	}
	token, err := c.InstallationToken(ctx, instID)
	if err != nil {
		return err
	}
	tctx := withToken(withMeta(ctx), token)
	err = fn(tctx)
	if err == nil {
		return nil
	}
	var a *APIError
	if errors.As(err, &a) && a.Status == http.StatusUnauthorized {
		c.invalidateInstallToken(instID)
		token, err = c.InstallationToken(ctx, instID)
		if err != nil {
			return err
		}
		return fn(withToken(withMeta(ctx), token))
	}
	return err
}

// invalidateInstallToken forces a re-mint on the next InstallationToken call
// (the 401-refresh path).
func (c *Client) invalidateInstallToken(installationID int64) {
	c.mu.Lock()
	delete(c.installTokens, installationID)
	c.mu.Unlock()
}

// evictLocked drops stale cache entries; call with mu held, on each store.
// The maps would otherwise grow unbounded (one entry per installation; one
// per distinct user token), so a store sweeps once the map passes the
// threshold.
func (c *Client) evictLocked(now time.Time) {
	if len(c.installTokens) > 128 {
		for id, e := range c.installTokens {
			if now.Sub(e.issuedAt) >= installTokenTTL {
				delete(c.installTokens, id)
			}
		}
	}
	if len(c.userVerifies) > 128 {
		for k, e := range c.userVerifies {
			if now.Sub(e.verifiedAt) >= verifyTTL {
				delete(c.userVerifies, k)
			}
		}
	}
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func derefStr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func derefInt(i *int64) int64 {
	if i == nil {
		return 0
	}
	return *i
}
