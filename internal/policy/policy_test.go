// Copyright 2026 The autopen Authors
// SPDX-License-Identifier: Apache-2.0

package policy

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

const testHeadSHA = "9d0e1f2a3b4c5d6e7f8091a2b3c4d5e6f7a8b9c0"

func TestCodeValues(t *testing.T) {
	codes := map[Code]string{
		CodeNotInstalled:    "NOT_INSTALLED",
		CodeNoWriteAccess:   "NO_WRITE_ACCESS",
		CodePRNotOpen:       "PR_NOT_OPEN",
		CodeNotAuthor:       "NOT_AUTHOR",
		CodeAlreadyApproved: "ALREADY_APPROVED",
		CodeCooldown:        "COOLDOWN",
		CodeRateLimited:     "RATE_LIMITED",
		CodeInvalidRequest:  "INVALID_REQUEST",
		CodeError:           "ERROR",
		CodeApproved:        "APPROVED",
	}
	for got, want := range codes {
		if string(got) != want {
			t.Errorf("code value = %q, want %q", got, want)
		}
	}
	for got, want := range map[Outcome]string{
		OutcomeApproved: "APPROVED",
		OutcomeDenied:   "DENIED",
		OutcomeError:    "ERROR",
	} {
		if string(got) != want {
			t.Errorf("outcome value = %q, want %q", got, want)
		}
	}
	for got, want := range map[PriorState]string{
		PriorNone:    "none",
		PriorCurrent: "current",
		PriorStale:   "stale",
	} {
		if string(got) != want {
			t.Errorf("prior state value = %q, want %q", got, want)
		}
	}
}

func TestShortSHA(t *testing.T) {
	cases := []struct {
		sha  string
		want string
	}{
		{testHeadSHA, testHeadSHA[:7]},
		{"9d0e1f2", "9d0e1f2"}, // exactly 7: unchanged
		{"9d0e1", "9d0e1"},     // shorter: unchanged
		{"", ""},
	}
	for _, tc := range cases {
		if got := shortSHA(tc.sha); got != tc.want {
			t.Errorf("shortSHA(%q) = %q, want %q", tc.sha, got, tc.want)
		}
	}
}

// stateCell covers the full PR-state input space: the three API states
// crossed with the draft flag and the AllowDrafts config value. The
// REQ-52 named cells (open, closed, draft-allowed, draft-blocked) are the
// "open/false/true", "closed/false/*", "open/true/true" and "open/true/false"
// cells.
type stateCell struct {
	name  string
	state string
	draft bool
	allow bool
}

type coolCell struct {
	name   string
	userOK bool
	repoOK bool
	retry  time.Duration
}

var (
	matrixStates = []stateCell{
		{"open", "open", false, true},
		{"open-drafts-blocked", "open", false, false},
		{"closed", "closed", false, true},
		{"closed-drafts-blocked", "closed", false, false},
		{"closed-draft", "closed", true, true},
		{"closed-draft-drafts-blocked", "closed", true, false},
		{"merged", "merged", false, true},
		{"merged-drafts-blocked", "merged", false, false},
		{"merged-draft", "merged", true, true},
		{"merged-draft-drafts-blocked", "merged", true, false},
		{"draft-allowed", "open", true, true},
		{"draft-blocked", "open", true, false},
	}
	matrixLevels   = []Permission{PermissionNone, PermissionRead, PermissionTriage, PermissionWrite, PermissionMaintain, PermissionAdmin}
	matrixFounds   = []bool{true, false}
	matrixRequire  = []bool{false, true}
	matrixSameAuth = []bool{true, false}
	matrixPriors   = []PriorState{PriorNone, PriorCurrent, PriorStale}
	matrixCoolds   = []coolCell{
		{"in-window", true, true, 0},
		{"user-exceeded", false, true, 120 * time.Second},
		{"repo-exceeded", true, false, 300 * time.Second},
		{"both-exceeded", false, false, 300 * time.Second},
	}
)

// TestDecideMatrix walks the full REQ-52 cartesian product:
// PR state × permission × author mode × staleness × cooldowns, with the
// installation slot fixed present+installed (the not-installed and
// partial-slot walks are covered separately). 6912 cells.
func TestDecideMatrix(t *testing.T) {
	for _, st := range matrixStates {
		for _, lv := range matrixLevels {
			for _, found := range matrixFounds {
				for _, req := range matrixRequire {
					for _, auth := range matrixSameAuth {
						for _, ps := range matrixPriors {
							for _, cd := range matrixCoolds {
								author := User{Login: "mallory", ID: 2}
								if auth {
									author = User{Login: "alice", ID: 1}
								}
								in := Input{
									User:          User{Login: "alice", ID: 1},
									RequireAuthor: req,
									AllowDrafts:   st.allow,
									Installation:  &Installation{ID: 9001, Installed: true},
									PR: &PR{
										Number:  42,
										Title:   "Fix charge rollback",
										State:   st.state,
										HeadSHA: testHeadSHA,
										Draft:   st.draft,
										Author:  author,
									},
									Permission: &PermissionCheck{Level: lv, Found: found},
									Prior:      &Prior{State: ps},
									Cooldowns:  &Cooldowns{UserOK: cd.userOK, RepoOK: cd.repoOK, RetryAfter: cd.retry},
								}
								got := Decide(in)
								want := Decision{
									Complete:   true,
									ShortSHA:   testHeadSHA[:7],
									Permission: &PermissionCheck{Level: lv, Found: found},
									Prior:      &Prior{State: ps},
								}
								switch {
								case st.state != "open" || (st.draft && !st.allow):
									want.Outcome, want.Code = OutcomeDenied, CodePRNotOpen
								case req && !auth:
									want.Outcome, want.Code = OutcomeDenied, CodeNotAuthor
								case !found || !AllowsWrite(lv):
									want.Outcome, want.Code = OutcomeDenied, CodeNoWriteAccess
								case ps == PriorCurrent:
									want.Outcome, want.Code = OutcomeDenied, CodeAlreadyApproved
								case !cd.userOK || !cd.repoOK:
									want.Outcome, want.Code = OutcomeDenied, CodeCooldown
									want.RetryAfter = cd.retry
								default:
									want.Outcome, want.Code = OutcomeApproved, CodeApproved
								}
								if !reflect.DeepEqual(got, want) {
									t.Errorf("Decide(state=%s level=%d found=%v requireAuthor=%v sameAuthor=%v prior=%s cooldown=%s) = %+v, want %+v",
										st.name, lv, found, req, auth, ps, cd.name, got, want)
									return // first mismatch is enough
								}
							}
						}
					}
				}
			}
		}
	}
}

// TestDecideOrder pins the A-37 walk order with every slot present: the
// returned code must come from the first failing step.
func TestDecideOrder(t *testing.T) {
	pass := &PermissionCheck{Level: PermissionAdmin, Found: true}
	fail := &PermissionCheck{Level: PermissionRead, Found: true}
	coolOK := &Cooldowns{UserOK: true, RepoOK: true}
	coolBad := &Cooldowns{UserOK: false, RepoOK: true, RetryAfter: time.Minute}

	mkInput := func(installed bool, state string, req bool, sameAuthor bool, perm *PermissionCheck, ps PriorState, cool *Cooldowns) Input {
		author := User{Login: "mallory", ID: 2}
		if sameAuthor {
			author = User{Login: "alice", ID: 1}
		}
		return Input{
			User:          User{Login: "alice", ID: 1},
			RequireAuthor: req,
			AllowDrafts:   true,
			Installation:  &Installation{ID: 9001, Installed: installed},
			PR: &PR{
				Number: 42, State: state, HeadSHA: testHeadSHA,
				Author: author,
			},
			Permission: perm,
			Prior:      &Prior{State: ps},
			Cooldowns:  cool,
		}
	}

	cases := []struct {
		name  string
		in    Input
		out   Outcome
		code  Code
		retry time.Duration
		short string
		perm  *PermissionCheck
		prior *Prior
	}{
		{
			name: "not installed wins over everything",
			in:   mkInput(false, "open", false, true, pass, PriorNone, coolOK),
			out:  OutcomeDenied, code: CodeNotInstalled,
			short: testHeadSHA[:7], perm: pass, prior: &Prior{State: PriorNone},
		},
		{
			name: "closed pr before author and permission",
			in:   mkInput(true, "closed", true, false, fail, PriorCurrent, coolBad),
			out:  OutcomeDenied, code: CodePRNotOpen,
			short: testHeadSHA[:7], perm: fail, prior: &Prior{State: PriorCurrent},
		},
		{
			name: "author before permission",
			in:   mkInput(true, "open", true, false, fail, PriorCurrent, coolBad),
			out:  OutcomeDenied, code: CodeNotAuthor,
			short: testHeadSHA[:7], perm: fail, prior: &Prior{State: PriorCurrent},
		},
		{
			name: "author skipped when requireAuthor off",
			in:   mkInput(true, "open", false, false, fail, PriorNone, coolOK),
			out:  OutcomeDenied, code: CodeNoWriteAccess,
			short: testHeadSHA[:7], perm: fail, prior: &Prior{State: PriorNone},
		},
		{
			name: "permission before prior",
			in:   mkInput(true, "open", false, true, fail, PriorCurrent, coolBad),
			out:  OutcomeDenied, code: CodeNoWriteAccess,
			short: testHeadSHA[:7], perm: fail, prior: &Prior{State: PriorCurrent},
		},
		{
			name: "prior before cooldowns",
			in:   mkInput(true, "open", false, true, pass, PriorCurrent, coolBad),
			out:  OutcomeDenied, code: CodeAlreadyApproved,
			short: testHeadSHA[:7], perm: pass, prior: &Prior{State: PriorCurrent},
		},
		{
			name: "cooldowns last",
			in:   mkInput(true, "open", false, true, pass, PriorStale, coolBad),
			out:  OutcomeDenied, code: CodeCooldown, retry: time.Minute,
			short: testHeadSHA[:7], perm: pass, prior: &Prior{State: PriorStale},
		},
		{
			name: "all pass",
			in:   mkInput(true, "open", false, true, pass, PriorStale, coolOK),
			out:  OutcomeApproved, code: CodeApproved,
			short: testHeadSHA[:7], perm: pass, prior: &Prior{State: PriorStale},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Decide(tc.in)
			want := Decision{
				Outcome: tc.out, Code: tc.code, Complete: true,
				RetryAfter: tc.retry, ShortSHA: tc.short,
				Permission: tc.perm, Prior: tc.prior,
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("Decide = %+v, want %+v", got, want)
			}
		})
	}
}

// TestDecideWalk pins the A-37 staged-contract: Decide is called after each
// fetched fact; Approved+!Complete means "fetch the next slot".
func TestDecideWalk(t *testing.T) {
	facts := []func(*Input){
		func(in *Input) { in.Installation = &Installation{ID: 9001, Installed: true} },
		func(in *Input) {
			in.PR = &PR{Number: 42, State: "open", HeadSHA: testHeadSHA, Author: User{Login: "alice", ID: 1}}
		},
		func(in *Input) { in.Permission = &PermissionCheck{Level: PermissionWrite, Found: true} },
		func(in *Input) { in.Prior = &Prior{State: PriorNone} },
		func(in *Input) { in.Cooldowns = &Cooldowns{UserOK: true, RepoOK: true} },
	}
	in := Input{User: User{Login: "alice", ID: 1}}
	for i := 0; ; i++ {
		got := Decide(in)
		if got.Outcome != OutcomeApproved || got.Code != CodeApproved {
			t.Fatalf("stage %d: outcome = %s/%s, want APPROVED/APPROVED", i, got.Outcome, got.Code)
		}
		wantComplete := i == len(facts)
		if got.Complete != wantComplete {
			t.Fatalf("stage %d: complete = %v, want %v", i, got.Complete, wantComplete)
		}
		if i == len(facts) {
			break // Approved+Complete ⇒ proceed to approve
		}
		facts[i](&in)
	}
}

// TestClassifyPrior covers the A-5 marker-or-identity fallback and the
// A-10 none/current/stale classification.
func TestClassifyPrior(t *testing.T) {
	const marker = "🚨 break-glass approval via autopen"
	old := "1111111222222233333333333333333333333333"
	other := "4444444555555566666666666666666666666666"

	cases := []struct {
		name    string
		reviews []Review
		want    PriorState
	}{
		{"nil reviews", nil, PriorNone},
		{"empty reviews", []Review{}, PriorNone},
		{
			name: "human review on head",
			reviews: []Review{
				{CommitID: testHeadSHA, Body: "lgtm", AuthorLogin: "bob", AuthorType: "User"},
			},
			want: PriorNone,
		},
		{
			name: "bot-suffixed login but User type does not match",
			reviews: []Review{
				{CommitID: testHeadSHA, Body: "lgtm", AuthorLogin: "autopen[bot]", AuthorType: "User"},
			},
			want: PriorNone,
		},
		{
			name: "different app bot",
			reviews: []Review{
				{CommitID: testHeadSHA, Body: "lgtm", AuthorLogin: "other[bot]", AuthorType: "Bot"},
			},
			want: PriorNone,
		},
		{
			name: "bot login case mismatch does not match",
			reviews: []Review{
				{CommitID: testHeadSHA, Body: "lgtm", AuthorLogin: "AUTOPEN[bot]", AuthorType: "Bot"},
			},
			want: PriorNone,
		},
		{
			name: "app identity on head is current",
			reviews: []Review{
				{CommitID: testHeadSHA, Body: "", AuthorLogin: "autopen[bot]", AuthorType: "Bot"},
			},
			want: PriorCurrent,
		},
		{
			name: "app identity on older commit is stale",
			reviews: []Review{
				{CommitID: old, Body: "", AuthorLogin: "autopen[bot]", AuthorType: "Bot"},
			},
			want: PriorStale,
		},
		{
			name: "marker fallback (Mannequin author) on head is current",
			reviews: []Review{
				{CommitID: testHeadSHA, Body: marker + "\nRequested by: @alice", AuthorLogin: "autopen", AuthorType: "Mannequin"},
			},
			want: PriorCurrent,
		},
		{
			name: "marker fallback on older commit is stale",
			reviews: []Review{
				{CommitID: old, Body: marker + "\nRequested by: @alice", AuthorLogin: "autopen", AuthorType: "Mannequin"},
			},
			want: PriorStale,
		},
		{
			name: "marker match is case-insensitive",
			reviews: []Review{
				{CommitID: testHeadSHA, Body: strings.ToUpper(marker), AuthorLogin: "autopen", AuthorType: "Mannequin"},
			},
			want: PriorCurrent,
		},
		{
			name: "marker with CRLF line ending still matches",
			reviews: []Review{
				{CommitID: testHeadSHA, Body: marker + "\r\nRequested by: @alice", AuthorLogin: "autopen", AuthorType: "Mannequin"},
			},
			want: PriorCurrent,
		},
		{
			name: "marker deeper than the first line does not match",
			reviews: []Review{
				{CommitID: testHeadSHA, Body: "prefix line\n" + marker, AuthorLogin: "autopen", AuthorType: "Mannequin"},
			},
			want: PriorNone,
		},
		{
			name: "stale app review plus human review on head",
			reviews: []Review{
				{CommitID: old, Body: "", AuthorLogin: "autopen[bot]", AuthorType: "Bot"},
				{CommitID: testHeadSHA, Body: "lgtm", AuthorLogin: "bob", AuthorType: "User"},
			},
			want: PriorStale,
		},
		{
			name: "stale app review plus app review on head is current",
			reviews: []Review{
				{CommitID: old, Body: marker, AuthorLogin: "autopen", AuthorType: "Mannequin"},
				{CommitID: testHeadSHA, Body: marker + "\nagain", AuthorLogin: "autopen", AuthorType: "Mannequin"},
			},
			want: PriorCurrent,
		},
		{
			name: "two stale app reviews are stale",
			reviews: []Review{
				{CommitID: old, Body: "", AuthorLogin: "autopen[bot]", AuthorType: "Bot"},
				{CommitID: other, Body: marker, AuthorLogin: "autopen", AuthorType: "Mannequin"},
			},
			want: PriorStale,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ClassifyPrior(tc.reviews, "autopen", marker, testHeadSHA)
			if got.State != tc.want {
				t.Errorf("ClassifyPrior = %q, want %q", got.State, tc.want)
			}
		})
	}
}
