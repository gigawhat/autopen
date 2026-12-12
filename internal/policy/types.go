// Copyright 2026 The autopen Authors
// SPDX-License-Identifier: Apache-2.0

// Package policy is autopen's pure decision core: it maps request-scoped
// facts to an outcome and code with no I/O (REQ-24). It imports stdlib only
// and is the single writer of the Code enum (PLAN.md C5).
package policy

import "time"

// Outcome is the top-level result of a decision.
type Outcome string

const (
	OutcomeApproved Outcome = "APPROVED"
	OutcomeDenied   Outcome = "DENIED"
	OutcomeError    Outcome = "ERROR"
)

// Code is the machine-readable reason for a Decision (REQ-9; A-11 adds
// INVALID_REQUEST). Canonical enum: only this package may add or change
// codes (PLAN.md File Ownership Map hotspot).
type Code string

const (
	CodeNotInstalled    Code = "NOT_INSTALLED"
	CodeNoWriteAccess   Code = "NO_WRITE_ACCESS"
	CodePRNotOpen       Code = "PR_NOT_OPEN"
	CodeNotAuthor       Code = "NOT_AUTHOR"
	CodeAlreadyApproved Code = "ALREADY_APPROVED"
	CodeCooldown        Code = "COOLDOWN"
	CodeRateLimited     Code = "RATE_LIMITED"
	CodeInvalidRequest  Code = "INVALID_REQUEST" // A-11
	CodeError           Code = "ERROR"
	CodeApproved        Code = "APPROVED" // A-39
)

// Permission is the abstract GitHub collaborator level (A-4).
type Permission int

const (
	PermissionNone Permission = iota
	PermissionRead
	PermissionTriage
	PermissionWrite
	PermissionMaintain
	PermissionAdmin
)

// User is the verified requester (REQ-7).
type User struct {
	Login string
	ID    int64
}

// PR is the request-scoped pull-request fact (C8 maps from githubapp.PR).
type PR struct {
	Number  int
	Title   string
	State   string
	HeadSHA string
	Draft   bool
	Author  User
}

// Installation is the App installation fact (C8 maps from the GraphQL lookup, A-3).
type Installation struct {
	ID        int64
	Installed bool
}

// PermissionCheck is the collaborator lookup result (C8 maps from CheckWriteAccess).
type PermissionCheck struct {
	Level Permission
	Found bool
}

// PriorState classifies prior App reviews (A-10).
type PriorState string

const (
	PriorNone    PriorState = "none"
	PriorCurrent PriorState = "current"
	PriorStale   PriorState = "stale"
)

// Prior is the idempotency classification over a PR's reviews (REQ-29).
type Prior struct {
	State PriorState
}

// Cooldowns is the non-consuming rate-window check result (C7, A-13);
// RetryAfter is the max of the failing windows.
type Cooldowns struct {
	UserOK     bool
	RepoOK     bool
	RetryAfter time.Duration
}

// Review is the decision-input shape of a PR review (C8 maps from
// githubapp.Review).
type Review struct {
	CommitID    string
	Body        string
	AuthorLogin string
	AuthorType  string
}

// Input carries the request-scoped facts available so far. Pointer slots
// are nil until the caller fetches them (A-37).
type Input struct {
	User          User          // always set (verified, REQ-7)
	RequireAuthor bool          // from config
	AllowDrafts   bool          // from config
	Installation  *Installation // nil = not yet checked (A-37)
	PR            *PR
	Permission    *PermissionCheck
	Prior         *Prior
	Cooldowns     *Cooldowns
}

// Decision is Decide's output. C8 renders templates from it; no message
// text lives here (PLAN.md C5).
type Decision struct {
	Outcome    Outcome
	Code       Code
	Complete   bool // A-37: true iff every lifecycle slot was present when the walk finished
	RetryAfter time.Duration
	ShortSHA   string
	Permission *PermissionCheck
	Prior      *Prior
}
