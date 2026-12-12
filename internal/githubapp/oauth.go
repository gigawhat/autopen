// Copyright 2026 The autopen Authors
// SPDX-License-Identifier: Apache-2.0

package githubapp

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/go-github/v93/github"
)

// OAuth web-flow paths (spike A-1: the documented flow; the PRD's
// /app/user-access-tokens endpoint is a 404).
const (
	oauthTokenPath = "/login/oauth/access_token"
	callbackPath   = "/login/callback"
)

// ExchangeCode trades the OAuth authorize code for a user access token.
// POST {web}/login/oauth/access_token with the client credentials and the
// code. redirect_uri is sent because the token endpoint enforces that it
// matches the callback URL registered on the App (spike: omitted →
// error=redirect_uri_mismatch); the registered callback is the A-16 web host
// plus the /login/callback route (PLAN HTTP table).
func (c *Client) ExchangeCode(ctx context.Context, code string) (string, error) {
	form := url.Values{
		"client_id":     {c.cfg.GitHubClientID},
		"client_secret": {c.cfg.GitHubClientSecret},
		"code":          {code},
		"redirect_uri":  {c.cfg.GitHubWebHost + callbackPath},
	}
	req, err := http.NewRequestWithContext(
		withMeta(ctx),
		http.MethodPost,
		c.cfg.GitHubWebHost+oauthTokenPath,
		strings.NewReader(form.Encode()),
	)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", c.restErr(ctx, err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return "", err
	}

	var accessToken, oauthErr, desc string
	trimmed := strings.TrimSpace(string(raw))
	if strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") || strings.HasPrefix(trimmed, "{") {
		var body struct {
			AccessToken      string `json:"access_token"`
			Error            string `json:"error"`
			ErrorDescription string `json:"error_description"`
		}
		if jerr := json.Unmarshal(raw, &body); jerr == nil {
			accessToken, oauthErr, desc = body.AccessToken, body.Error, body.ErrorDescription
		}
	} else if kv, perr := url.ParseQuery(string(raw)); perr == nil {
		accessToken = kv.Get("access_token")
		oauthErr = kv.Get("error")
		desc = kv.Get("error_description")
	}

	if accessToken == "" {
		msg := oauthErr
		if desc != "" {
			msg = oauthErr + ": " + desc
		}
		if msg == "" {
			msg = "no access_token in response"
		}
		status := resp.StatusCode
		if status < http.StatusBadRequest {
			status = http.StatusBadRequest // OAuth errors can ride HTTP 200
		}
		return "", &APIError{
			Status:     status,
			RequestID:  metaFrom(ctx).requestID,
			RetryAfter: metaFrom(ctx).retryAfter,
			Msg:        msg,
		}
	}
	return accessToken, nil
}

// VerifyUser re-verifies the user token via GET /user — the session cookie
// alone is never trusted (REQ-7). Results are cached 60 s keyed by
// hex(SHA-256(token)); the raw token never becomes a key or appears in logs
// (A-25). A 401 → ErrTokenInvalid (REQ-38) and is not cached.
func (c *Client) VerifyUser(ctx context.Context, token string) (User, error) {
	key := sha256Hex(token)
	c.mu.Lock()
	if e, ok := c.userVerifies[key]; ok && time.Since(e.verifiedAt) < verifyTTL {
		c.mu.Unlock()
		return e.user, nil
	}
	c.mu.Unlock()

	tctx := withToken(withMeta(ctx), token)
	req, err := c.rest.NewRequest(tctx, http.MethodGet, "user", nil)
	if err != nil {
		return User{}, err
	}
	var u github.User
	if _, err := c.rest.Do(req, &u); err != nil {
		err = c.restErr(tctx, err)
		if a, ok := err.(*APIError); ok && a.Status == http.StatusUnauthorized {
			return User{}, ErrTokenInvalid
		}
		return User{}, err
	}

	user := User{Login: derefStr(u.Login), ID: derefInt(u.ID)}
	now := time.Now()
	c.mu.Lock()
	c.userVerifies[key] = verifyEntry{user: user, verifiedAt: now}
	c.evictLocked(now)
	c.mu.Unlock()
	return user, nil
}
