// Copyright 2026 The autopen Authors
// SPDX-License-Identifier: Apache-2.0

package githubapp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/google/go-github/v93/github"
)

// InstallationID resolves the App's installation for the repo via REST
// GET /repos/{o}/{r}/installation with the App JWT (spike A-3: the GraphQL
// field does not exist and App JWTs cannot use /graphql at all, so the
// documented A-3 fallback is the only path). A bare 404 — not installed, or
// repo not visible — returns found=false, err=nil: no repo-existence
// leakage (REQ-26).
func (c *Client) InstallationID(ctx context.Context, owner, repo string) (int64, bool, error) {
	jwt, err := c.AppJWT()
	if err != nil {
		return 0, false, err
	}
	tctx := withToken(withMeta(ctx), jwt)
	req, err := c.rest.NewRequest(
		tctx,
		http.MethodGet,
		fmt.Sprintf("repos/%s/%s/installation", url.PathEscape(owner), url.PathEscape(repo)),
		nil,
	)
	if err != nil {
		return 0, false, err
	}
	var inst github.Installation
	if _, err := c.rest.Do(req, &inst); err != nil {
		if a, ok := c.restErr(tctx, err).(*APIError); ok && a.Status == http.StatusNotFound {
			return 0, false, nil
		}
		return 0, false, c.restErr(tctx, err)
	}
	if inst.ID == nil || *inst.ID == 0 {
		return 0, false, nil
	}
	return *inst.ID, true, nil
}

// InstallationToken returns a valid installation token, issuing one
// (POST /app/installations/{id}/access_tokens with a fresh App JWT) and
// reusing the cached copy until it is 55 min old — GitHub tokens are valid
// 1 h, so the early refresh keeps every use inside the validity window
// (A-25). Issued tokens are stateless ghs_* values of variable length
// (spike: 383 chars); no shape validation is done.
func (c *Client) InstallationToken(ctx context.Context, installationID int64) (string, error) {
	if installationID <= 0 {
		return "", errors.New("installation id must be positive")
	}
	now := time.Now()
	c.mu.Lock()
	if e, ok := c.installTokens[installationID]; ok && now.Sub(e.issuedAt) < installTokenTTL {
		c.mu.Unlock()
		return e.token, nil
	}
	c.mu.Unlock()

	token, err := c.mintInstallationToken(ctx, installationID)
	if err != nil {
		return "", err
	}
	c.mu.Lock()
	c.installTokens[installationID] = tokenEntry{token: token, issuedAt: now}
	c.evictLocked(now)
	c.mu.Unlock()
	return token, nil
}

// mintInstallationToken issues a token. The endpoint accepts the App JWT
// only (spike A-3: user tokens and installation tokens 401).
func (c *Client) mintInstallationToken(ctx context.Context, installationID int64) (string, error) {
	jwt, err := c.AppJWT()
	if err != nil {
		return "", err
	}
	tctx := withToken(withMeta(ctx), jwt)
	tok, _, err := c.rest.Apps.CreateInstallationToken(tctx, installationID, nil)
	if err != nil {
		return "", c.restErr(tctx, err)
	}
	if tok == nil || tok.Token == nil || *tok.Token == "" {
		return "", errors.New("github returned no installation token")
	}
	return *tok.Token, nil
}
