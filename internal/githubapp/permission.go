// Copyright 2026 The autopen Authors
// SPDX-License-Identifier: Apache-2.0

package githubapp

import (
	"context"
	"strings"

	"github.com/shurcooL/githubv4"

	"forgejo.tailf3731.ts.net/gigawhat/autopen/internal/config"
)

// collaborator* are the GraphQL response shapes for CheckWriteAccess. The
// graphql tags carry the query (arguments included); the json tags pin the
// response field names.
type collaboratorQuery struct {
	Repository *collaboratorRepo `json:"repository" graphql:"repository(owner: $owner, name: $name)"`
}

type collaboratorRepo struct {
	Collaborators *collaboratorConnection `json:"collaborators" graphql:"collaborators(affiliation: $affiliation, login: $login, first: $first, after: $after)"`
}

type collaboratorConnection struct {
	TotalCount int `json:"totalCount" graphql:"totalCount"`
	PageInfo   struct {
		HasNextPage bool   `json:"hasNextPage" graphql:"hasNextPage"`
		EndCursor   string `json:"endCursor" graphql:"endCursor"`
	} `json:"pageInfo" graphql:"pageInfo"`
	Edges []collaboratorEdge `json:"edges" graphql:"edges"`
}

type collaboratorEdge struct {
	Node       *collaboratorNode `json:"node" graphql:"node"`
	Permission string            `json:"permission" graphql:"permission"`
}

type collaboratorNode struct {
	Login      string `json:"login" graphql:"login"`
	DatabaseID int64  `json:"databaseId" graphql:"databaseId"`
}

// CheckWriteAccess asks GitHub for the requester's collaborator permission
// via the login-filtered GraphQL collaborators connection (spike A-4: the
// login: argument is pinned; the PRD's collaboratorRoles field does not
// exist) with the installation token. It pages at 100 per page following
// hasNextPage, hard-capped at 10 pages → ErrLookupTruncated (A-12: the cap
// is unreachable for a login-filtered query but bounds an unfiltered
// regression fail-closed). rawLevel is the GitHub enum lowercased ("write",
// …) or "" when the requester is absent; C5 ParsePermission normalizes
// casing.
func (c *Client) CheckWriteAccess(ctx context.Context, owner, repo, login string, aff config.Affiliation) (string, bool, error) {
	var (
		rawLevel string
		found    bool
	)
	err := c.tokenCall(ctx, owner, repo, func(tctx context.Context) error {
		after := (*githubv4.String)(nil)
		vars := map[string]any{
			"owner":       githubv4.String(owner),
			"name":        githubv4.String(repo),
			"login":       githubv4.String(login),
			"first":       githubv4.Int(100),
			"affiliation": githubv4.CollaboratorAffiliation(affiliationArg(aff)),
			"after":       after,
		}
		for page := 0; ; page++ {
			var q collaboratorQuery
			if err := c.gql.Query(tctx, &q, vars); err != nil {
				return c.gqlErr(tctx, err)
			}
			if q.Repository == nil || q.Repository.Collaborators == nil {
				// Repository not visible to the installation token: the
				// requester is not a collaborator (not an error).
				return nil
			}
			conn := q.Repository.Collaborators
			for _, e := range conn.Edges {
				if e.Node != nil && strings.EqualFold(e.Node.Login, login) {
					found = true
					rawLevel = strings.ToLower(e.Permission)
				}
			}
			if !conn.PageInfo.HasNextPage {
				return nil
			}
			if page+1 >= lookupPageCap {
				return ErrLookupTruncated
			}
			cursor := conn.PageInfo.EndCursor
			vars["after"] = githubv4.NewString(githubv4.String(cursor))
		}
	})
	if err != nil {
		return "", false, err
	}
	return rawLevel, found, nil
}

// affiliationArg maps the C2-validated value (direct|all) to the GraphQL
// enum (DIRECT|ALL, case-sensitive).
func affiliationArg(aff config.Affiliation) string {
	if strings.EqualFold(string(aff), "all") {
		return "ALL"
	}
	return "DIRECT"
}
