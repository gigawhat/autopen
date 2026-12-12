// Copyright 2026 The autopen Authors
// SPDX-License-Identifier: Apache-2.0

package policy

import "strings"

// Decide evaluates lifecycle steps in fixed order — installation → PR state
// → author (if RequireAuthor) → permission → prior → cooldowns —
// considering only non-nil slots, and returns the first failing step.
// Complete reports whether every slot was present when the walk finished.
// The caller (C8) invokes Decide after each fetched fact:
// Outcome != Approved ⇒ stop (render + audit); Approved && !Complete ⇒
// fetch the next fact and call again; Approved && Complete ⇒ approve. (A-37)
func Decide(in Input) Decision {
	d := Decision{
		Complete:   in.Installation != nil && in.PR != nil && in.Permission != nil && in.Prior != nil && in.Cooldowns != nil,
		Permission: in.Permission,
		Prior:      in.Prior,
	}
	if in.PR != nil {
		d.ShortSHA = shortSHA(in.PR.HeadSHA)
	}
	fail := func(code Code) Decision {
		d.Outcome = OutcomeDenied
		d.Code = code
		return d
	}

	if in.Installation != nil && !in.Installation.Installed {
		return fail(CodeNotInstalled)
	}
	if in.PR != nil && !prOpen(in.PR, in.AllowDrafts) {
		return fail(CodePRNotOpen)
	}
	if in.RequireAuthor && in.PR != nil && in.PR.Author.ID != in.User.ID {
		return fail(CodeNotAuthor)
	}
	// REQ-28: the requester must be present with write-or-above. A
	// not-found requester carries PermissionNone from C8, so AllowsWrite
	// alone would suffice; the Found check fails closed against a mapping
	// that set a level without a hit.
	if in.Permission != nil && (!in.Permission.Found || !AllowsWrite(in.Permission.Level)) {
		return fail(CodeNoWriteAccess)
	}
	if in.Prior != nil && in.Prior.State == PriorCurrent {
		return fail(CodeAlreadyApproved)
	}
	if in.Cooldowns != nil && (!in.Cooldowns.UserOK || !in.Cooldowns.RepoOK) {
		d.RetryAfter = in.Cooldowns.RetryAfter
		return fail(CodeCooldown)
	}

	d.Outcome = OutcomeApproved
	d.Code = CodeApproved
	return d
}

// prOpen: state must be exactly "open" (the GitHub API's casing); any other
// state denies, and a draft additionally requires AllowDrafts (REQ-27).
func prOpen(pr *PR, allowDrafts bool) bool {
	if pr.State != "open" {
		return false
	}
	return allowDrafts || !pr.Draft
}

func shortSHA(sha string) string {
	if len(sha) <= 7 {
		return sha
	}
	return sha[:7]
}

// ClassifyPrior is the idempotency filter (REQ-29, A-5): a review "is App"
// when (AuthorType == "Bot" && AuthorLogin == appSlug+"[bot]") OR
// strings.EqualFold(first line of Body, marker). Any App review with
// CommitID == headSHA ⇒ PriorCurrent; else any App review ⇒ PriorStale;
// else PriorNone.
func ClassifyPrior(reviews []Review, appSlug, marker, headSHA string) Prior {
	wantLogin := appSlug + "[bot]"
	seenApp := false
	for i := range reviews {
		r := &reviews[i]
		if !isAppReview(r, wantLogin, marker) {
			continue
		}
		if r.CommitID == headSHA {
			return Prior{State: PriorCurrent}
		}
		seenApp = true
	}
	if seenApp {
		return Prior{State: PriorStale}
	}
	return Prior{State: PriorNone}
}

func isAppReview(r *Review, wantLogin, marker string) bool {
	if r.AuthorType == "Bot" && r.AuthorLogin == wantLogin {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(firstLine(r.Body)), marker)
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
