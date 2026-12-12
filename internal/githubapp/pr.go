// Copyright 2026 The autopen Authors
// SPDX-License-Identifier: Apache-2.0

package githubapp

import (
	"context"
)

// FetchPR reads the PR state with the installation token. A 404 (missing
// number, closed PR, or repo not visible to the token) surfaces as
// *APIError{404}; C8 maps every 404 to PR_NOT_OPEN (A-49: no
// PR-existence leakage).
func (c *Client) FetchPR(ctx context.Context, owner, repo string, number int) (PR, error) {
	var out PR
	err := c.tokenCall(ctx, owner, repo, func(tctx context.Context) error {
		p, _, err := c.rest.PullRequests.Get(tctx, owner, repo, number)
		if err != nil {
			return c.restErr(tctx, err)
		}
		num := 0
		if p.Number != nil {
			num = *p.Number
		}
		out = PR{
			Number:  num,
			Title:   derefStr(p.Title),
			State:   derefStr(p.State),
			Draft:   p.Draft != nil && *p.Draft,
			HeadSHA: "",
		}
		if p.User != nil {
			out.Author = User{Login: derefStr(p.User.Login), ID: derefInt(p.User.ID)}
		}
		if p.Head != nil {
			out.HeadSHA = derefStr(p.Head.SHA)
		}
		out.URL = derefStr(p.HTMLURL)
		return nil
	})
	if err != nil {
		return PR{}, err
	}
	return out, nil
}
