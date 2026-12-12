// Copyright 2026 The autopen Authors
// SPDX-License-Identifier: Apache-2.0

package web

import (
	"fmt"
	"net/http"
	"net/url"

	"forgejo.tailf3731.ts.net/gigawhat/autopen/internal/audit"
	"forgejo.tailf3731.ts.net/gigawhat/autopen/internal/session"
)

// The user-facing messages pinned by PLAN.md A-52. Tests assert them
// verbatim; changing one is a PLAN.md change first (A-52), then code and
// tests together.

// msgNotInstalled is the NOT_INSTALLED message; {repo} is the A-43
// lowercase owner/repo pair.
func msgNotInstalled(repo string) string {
	return "autopen is not installed on " + repo + ". A repository admin can install the autopen GitHub App to enable break-glass approvals."
}

// msgNoWriteAccess is the NO_WRITE_ACCESS message (REQ-10/A-9): the
// requester's own level, plus the found level only when the lookup
// returned a non-none one.
func msgNoWriteAccess(login, level string) string {
	msg := "write access not found for @" + login + "."
	if level != "" && level != "none" {
		msg += " (found: " + level + ")"
	}
	return msg
}

func msgPRNotOpen(n int) string {
	return fmt.Sprintf("PR #%d is not open.", n)
}

func msgNotAuthor() string {
	return "Only the PR author can break glass for this PR (author-only mode is enabled)."
}

func msgAlreadyApproved(shortSHA string) string {
	return "autopen already approved this PR on the current commit " + shortSHA + "."
}

func msgCooldown(secs int) string {
	return fmt.Sprintf("Too many break-glass requests in the last hour (per-user or per-repository limit). Retry after %d s.", secs)
}

func msgRateLimited(secs int) string {
	return fmt.Sprintf("You are submitting requests too quickly. Retry after %d s.", secs)
}

// msgInvalidURL is the pinned INVALID_REQUEST (URL) message. The PLAN pins
// https://{webHost}/… with the host, so the configured (full-URL) web host
// is reduced to its host here.
func msgInvalidURL(webHost string) string {
	host := webHost
	if u, err := url.Parse(webHost); err == nil && u.Host != "" {
		host = u.Host
	}
	return "The PR URL must look like https://" + host + "/{owner}/{repo}/pull/{n} on the configured GitHub host."
}

func msgInvalidReason() string {
	return "Reason must be between 10 and 5000 characters."
}

func msgRateLimitError(secs int) string {
	return fmt.Sprintf("GitHub rate-limited the request. Please retry in %d s.", secs)
}

func msgTimeout() string {
	return "The GitHub request timed out. Please retry."
}

func msgCommitMoved() string {
	return "The PR changed after we checked it. Please submit the request again."
}

func msgAPIError(status int) string {
	return fmt.Sprintf("The GitHub request failed (HTTP %d). Please retry or contact a maintainer.", status)
}

// msgStaleHint is the success-page hint for a re-approval (A-10).
const msgStaleHint = "Note: an earlier autopen approval was on an older commit; this approval applies to the current head."

// msgCodeOwnerCaveat is the static REQ-8 caveat (A-22: always shown;
// detection would need more App permissions — OOS-6).
const msgCodeOwnerCaveat = "If the target branch requires code-owner approval, the autopen App's approval may not make the PR mergeable — the App is not a code owner."

// msgSigninCancelled is the OAuth consent-cancelled page (REQ-38).
const msgSigninCancelled = "Sign-in was cancelled. You can try again."

// msgSessionExpired is the session-expired notice (REQ-38).
const msgSessionExpired = "Your GitHub session expired. Please sign in again."

// msgSigninFailed covers the unpinned callback-failure cases; PLAN.md pins
// no text for them.
const msgSigninFailed = "Sign-in could not be completed. Please sign in again."

// formData drives templates/form.tmpl: the GET / page and the 400
// INVALID_REQUEST re-render with submitted values preserved (A-40/A-11).
type formData struct {
	Login  string
	CSRF   string
	PRURL  string
	Reason string
	Error  string // pinned INVALID_REQUEST message
	Notice string // pinned REQ-38 banner
}

// resultData drives templates/result.tmpl: every denial, ERROR and the
// 429 RATE_LIMITED result (A-40).
type resultData struct {
	Login      string
	CSRF       string
	Heading    string
	Message    string
	Code       string
	RequestID  string
	PRURL      string // canonical; "" hides the row
	PRNumber   int
	RetryAfter int // seconds; 0 hides the row
}

// successData drives templates/success.tmpl (REQ-8 caveat, A-10 hint).
type successData struct {
	Login     string
	CSRF      string
	RequestID string
	ReviewURL string
	PRURL     string
	StaleHint string // pinned; "" when prior is not stale
	CodeOwner string // pinned static caveat (A-22: always shown)
}

// noticeData drives templates/notice.tmpl (login edge cases, REQ-38).
type noticeData struct {
	Heading string
	Message string
}

// The page names render() executes: the base names of the template files
// (A-33/REQ-21). Each file's title/content blocks resolve within its own
// parsed set, so the names double as the per-page template set keys.
const (
	pageForm    = "form.tmpl"
	pageResult  = "result.tmpl"
	pageSuccess = "success.tmpl"
	pageNotice  = "notice.tmpl"
)

// render writes a template page with the pinned Content-Type.
func (s *Server) render(w http.ResponseWriter, r *http.Request, status int, page string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := s.pages[page].Execute(w, data); err != nil {
		requestLog(r).Error("template render failed", "page", page, "error", err)
	}
}

// formPage fills formData. notice shows the pinned REQ-38 banner for the
// values the redirect flow carries.
func (s *Server) formPage(sess *session.Session, notice, prURL, reason, errText string) formData {
	data := formData{Login: sess.Login, CSRF: sess.CSRF, PRURL: prURL, Reason: reason}
	if notice == "session_expired" {
		data.Notice = msgSessionExpired
	}
	data.Error = errText
	return data
}

// resultPage fills resultData from the audit event and terminal. The
// result page shows the code, the request id, the PR (when known) and the
// retry-after (when any) — PLAN.md A-52.
func (s *Server) resultPage(sess *session.Session, requestID string, ev *audit.Event, ref *PRRef, heading, message string, retryAfter int) resultData {
	d := resultData{
		Login:      sess.Login,
		CSRF:       sess.CSRF,
		Heading:    heading,
		Message:    message,
		Code:       string(ev.Code),
		RequestID:  requestID,
		RetryAfter: retryAfter,
	}
	if ref != nil {
		d.PRURL = ref.URL
		d.PRNumber = ref.Number
	}
	return d
}

// successPage fills successData (REQ-8/A-10/A-22).
func (s *Server) successPage(sess *session.Session, requestID, reviewURL string, ref *PRRef, staleHint string) successData {
	d := successData{
		Login:     sess.Login,
		CSRF:      sess.CSRF,
		RequestID: requestID,
		ReviewURL: reviewURL,
		StaleHint: staleHint,
		CodeOwner: msgCodeOwnerCaveat,
	}
	if ref != nil {
		d.PRURL = ref.URL
	}
	return d
}
