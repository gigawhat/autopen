// Copyright 2026 The autopen Authors
// SPDX-License-Identifier: Apache-2.0

package githubapp

import (
	"context"
	"strings"

	"github.com/google/go-github/v93/github"
)

// ReviewMarkerLine is the first line of every autopen review body (A-14):
// the stable marker the idempotency fallback (A-5) matches on.
const ReviewMarkerLine = "🚨 break-glass approval via autopen"

// BuildReviewBody renders the exact A-14 template:
//
//	🚨 break-glass approval via autopen
//	Requested by: @<login>
//	Request ID: <requestID>
//	Reason:
//	> <each reason line, prefixed "> ">
func BuildReviewBody(login, reason, requestID string) string {
	var b strings.Builder
	b.WriteString(ReviewMarkerLine)
	b.WriteByte('\n')
	b.WriteString("Requested by: @")
	b.WriteString(login)
	b.WriteByte('\n')
	b.WriteString("Request ID: ")
	b.WriteString(requestID)
	b.WriteString("\nReason:\n")
	lines := strings.Split(reason, "\n")
	for i, line := range lines {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString("> ")
		b.WriteString(line)
	}
	return b.String()
}

// ListAppReviews returns every review on the PR (installation token),
// including the App's own; C5 ClassifyPrior does the identity matching
// (A-5). Pages at 100 per page until a short page; the request's 25 s
// deadline (A-18) bounds the loop (no separate cap is pinned for reviews —
// A-12 covers the collaborator lookup only).
func (c *Client) ListAppReviews(ctx context.Context, owner, repo string, number int) ([]Review, error) {
	var reviews []Review
	err := c.tokenCall(ctx, owner, repo, func(tctx context.Context) error {
		// GitHub page numbers are 1-indexed (ListOptions{Page: 1} is the
		// first page; Page 0 sends no parameter and would refetch page 1).
		for page := 1; ; page++ {
			items, _, err := c.rest.PullRequests.ListReviews(tctx, owner, repo, number, &github.ListOptions{Page: page, PerPage: 100})
			if err != nil {
				return c.restErr(tctx, err)
			}
			for _, r := range items {
				reviews = append(reviews, toReview(r))
			}
			if len(items) < 100 {
				return nil
			}
		}
	})
	if err != nil {
		return nil, err
	}
	return reviews, nil
}

// Approve posts an APPROVE review (installation token) pinned to commitID —
// the head SHA fetched in step 4 (A-17). A 404/422 means the head moved
// between the check and this call; C8 maps it to commit_moved.
func (c *Client) Approve(ctx context.Context, owner, repo string, number int, commitID, body string) (string, error) {
	var htmlURL string
	err := c.tokenCall(ctx, owner, repo, func(tctx context.Context) error {
		ev := "APPROVE"
		in := &github.PullRequestReviewRequest{
			Event:    &ev,
			Body:     &body,
			CommitID: &commitID,
		}
		r, _, err := c.rest.PullRequests.CreateReview(tctx, owner, repo, number, in)
		if err != nil {
			return c.restErr(tctx, err)
		}
		htmlURL = derefStr(r.HTMLURL)
		return nil
	})
	if err != nil {
		return "", err
	}
	return htmlURL, nil
}

func toReview(r *github.PullRequestReview) Review {
	rv := Review{
		ID:       derefInt(r.ID),
		CommitID: derefStr(r.CommitID),
		Body:     derefStr(r.Body),
		HTMLURL:  derefStr(r.HTMLURL),
	}
	if r.User != nil {
		rv.AuthorLogin = derefStr(r.User.Login)
		rv.AuthorType = derefStr(r.User.Type)
	}
	if r.SubmittedAt != nil {
		rv.CreatedAt = r.SubmittedAt.Time
	}
	return rv
}
