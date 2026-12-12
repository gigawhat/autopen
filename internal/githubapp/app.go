// Copyright 2026 The autopen Authors
// SPDX-License-Identifier: Apache-2.0

package githubapp

import (
	"context"
	"net/http"

	"github.com/google/go-github/v93/github"
)

// AppSlug returns the App's slug (GET /app, App JWT) for review-author
// identity matching (A-44/A-5).
//
// Fetched per call: A-44 suggested an in-process cache, but the state
// whitelist (PLAN §In-service state: "nothing else is stored"; invariant 2:
// only rate limits + the two A-25 caches are mutable) admits no third cache,
// so the slug is a per-request read. GET /app is cheap and needs no repo
// scope.
func (c *Client) AppSlug(ctx context.Context) (string, error) {
	jwt, err := c.AppJWT()
	if err != nil {
		return "", err
	}
	tctx := withToken(withMeta(ctx), jwt)
	req, err := c.rest.NewRequest(tctx, http.MethodGet, "app", nil)
	if err != nil {
		return "", err
	}
	var a github.App
	if _, err := c.rest.Do(req, &a); err != nil {
		return "", c.restErr(tctx, err)
	}
	return derefStr(a.Slug), nil
}
