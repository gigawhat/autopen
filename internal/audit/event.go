// Copyright 2026 The autopen Authors
// SPDX-License-Identifier: Apache-2.0

// Package audit is autopen's audit trail (PLAN.md C6): the single
// break-glass event shape pinned by A-19 and its renderer. Emit writes
// exactly one synchronous log line per request (REQ-19); events are
// append-only — there is no update or delete path in this package or
// anywhere in the service (REQ-16). It imports internal/policy only, for
// the Code type (PLAN.md dependency rule); it decides nothing (C5) and
// never sets up a logger (C9).
package audit

import (
	"time"

	"forgejo.tailf3731.ts.net/gigawhat/autopen/internal/policy"
)

// PermissionEvidence is the requester's own permission as found by the
// step-6 check (A-9). It never references any other user.
type PermissionEvidence struct {
	WriteFound bool   `json:"write_found"` // A-9
	Level      string `json:"level"`       // requester's own level, lowercase; "" when not found
}

// ErrorDetail carries the GitHub failure behind an ERROR outcome (A-18).
type ErrorDetail struct {
	GitHubStatus    *int   `json:"github_status,omitempty"`
	GitHubRequestID string `json:"github_request_id,omitempty"`
	RetryAfter      *int   `json:"retry_after,omitempty"` // seconds
	Detail          string `json:"detail,omitempty"`      // "timeout" | "commit_moved" | "permission_lookup_truncated" | "api_error"
}

// Event is the complete break-glass audit event (A-19). Producers fill the
// fields their lifecycle path determined; Emit omits the zero values.
type Event struct {
	RequestID          string              // 32 hex (A-20) — always present
	RequesterLogin     string              // always present
	RequesterID        int64               // always present
	Repo               string              // "owner/repo" lowercase (A-43); omitted if undetermined
	PRNumber           *int                // omitted if undetermined
	PRURL              string              // canonical (A-43); omitted if undetermined
	PRHeadSHA          string              // 40 hex; omitted if undetermined
	PRTitle            string              // omitted if undetermined
	Reason             string              // verbatim (REQ-20); omitted if the field was absent
	InstallationFound  *bool               // omitted until step 3
	InstallationID     *int64              // omitted when InstallationFound == false
	PermissionEvidence *PermissionEvidence // omitted until step 6
	PriorApproval      *string             // "none" | "current" | "stale" (A-10); omitted until step 7
	Outcome            string              // "APPROVED" | "DENIED" | "ERROR" — always
	Code               policy.Code         // always (A-39: "APPROVED" on success)
	ErrorDetail        *ErrorDetail        // present iff Outcome == "ERROR"
	ReviewURL          string              // present iff Outcome == "APPROVED"
	ReceivedAt         time.Time           // always (RFC 3339 UTC)
	DecidedAt          time.Time           // always
	GitHubCompletedAt  *time.Time          // set when the step-9 call returns (any result); omitted otherwise
}
