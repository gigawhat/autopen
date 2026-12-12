// Copyright 2026 The autopen Authors
// SPDX-License-Identifier: Apache-2.0

package audit

import "log/slog"

// Emitter renders Events on a handed-in logger. The logger is owned by the
// caller (C9 sets it up); this package performs no I/O beyond the one line
// per Emit (PLAN.md C6).
type Emitter struct {
	log *slog.Logger
}

// NewEmitter binds the emitter to l (PLAN.md C6).
func NewEmitter(l *slog.Logger) *Emitter {
	return &Emitter{log: l}
}

// Emit writes exactly one synchronous log line per Event (REQ-19):
// Info("break_glass", …) with the A-19 attribute names. Nil pointers, zero
// strings, zero numbers and zero times are omitted — an attribute is never
// rendered as null or 0 (A-39/A-40).
func (e *Emitter) Emit(ev Event) {
	attrs := make([]any, 0, 20)
	if ev.RequestID != "" {
		attrs = append(attrs, slog.String("request_id", ev.RequestID))
	}
	if ev.RequesterLogin != "" {
		attrs = append(attrs, slog.String("requester_login", ev.RequesterLogin))
	}
	if ev.RequesterID != 0 {
		attrs = append(attrs, slog.Int64("requester_id", ev.RequesterID))
	}
	if ev.Repo != "" {
		attrs = append(attrs, slog.String("repo", ev.Repo))
	}
	if ev.PRNumber != nil {
		attrs = append(attrs, slog.Int("pr_number", *ev.PRNumber))
	}
	if ev.PRURL != "" {
		attrs = append(attrs, slog.String("pr_url", ev.PRURL))
	}
	if ev.PRHeadSHA != "" {
		attrs = append(attrs, slog.String("pr_head_sha", ev.PRHeadSHA))
	}
	if ev.PRTitle != "" {
		attrs = append(attrs, slog.String("pr_title", ev.PRTitle))
	}
	if ev.Reason != "" {
		attrs = append(attrs, slog.String("reason", ev.Reason))
	}
	if ev.InstallationFound != nil {
		attrs = append(attrs, slog.Bool("installation_found", *ev.InstallationFound))
	}
	if ev.InstallationID != nil {
		attrs = append(attrs, slog.Int64("installation_id", *ev.InstallationID))
	}
	if ev.PermissionEvidence != nil {
		attrs = append(attrs, evidenceAttr(*ev.PermissionEvidence))
	}
	if ev.PriorApproval != nil {
		attrs = append(attrs, slog.String("prior_approval", *ev.PriorApproval))
	}
	if ev.Outcome != "" {
		attrs = append(attrs, slog.String("outcome", ev.Outcome))
	}
	if ev.Code != "" {
		attrs = append(attrs, slog.String("code", string(ev.Code)))
	}
	if ev.ErrorDetail != nil {
		attrs = append(attrs, errorDetailAttr(*ev.ErrorDetail))
	}
	if ev.ReviewURL != "" {
		attrs = append(attrs, slog.String("review_url", ev.ReviewURL))
	}
	// A-19 pins RFC 3339 UTC; normalize so a producer zone cannot drift the schema.
	if !ev.ReceivedAt.IsZero() {
		attrs = append(attrs, slog.Time("received_at", ev.ReceivedAt.UTC()))
	}
	if !ev.DecidedAt.IsZero() {
		attrs = append(attrs, slog.Time("decided_at", ev.DecidedAt.UTC()))
	}
	if ev.GitHubCompletedAt != nil && !ev.GitHubCompletedAt.IsZero() {
		attrs = append(attrs, slog.Time("github_completed_at", ev.GitHubCompletedAt.UTC()))
	}
	e.log.Info("break_glass", attrs...)
}

// evidenceAttr renders permission_evidence in A-19 key order. write_found is
// always emitted: false is a meaningful value (A-9); a zero level is
// omitted (A-39).
func evidenceAttr(pe PermissionEvidence) slog.Attr {
	attrs := []any{slog.Bool("write_found", pe.WriteFound)}
	if pe.Level != "" {
		attrs = append(attrs, slog.String("level", pe.Level))
	}
	return slog.Group("permission_evidence", attrs...)
}

// errorDetailAttr renders error_detail in A-19 key order, omitting zero
// fields (the contract's json tags are all omitempty).
func errorDetailAttr(d ErrorDetail) slog.Attr {
	var attrs []any
	if d.GitHubStatus != nil {
		attrs = append(attrs, slog.Int("github_status", *d.GitHubStatus))
	}
	if d.GitHubRequestID != "" {
		attrs = append(attrs, slog.String("github_request_id", d.GitHubRequestID))
	}
	if d.RetryAfter != nil {
		attrs = append(attrs, slog.Int("retry_after", *d.RetryAfter))
	}
	if d.Detail != "" {
		attrs = append(attrs, slog.String("detail", d.Detail))
	}
	return slog.Group("error_detail", attrs...)
}
