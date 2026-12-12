// Copyright 2026 The autopen Authors
// SPDX-License-Identifier: Apache-2.0

package web

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"time"

	"forgejo.tailf3731.ts.net/gigawhat/autopen/internal/audit"
	"forgejo.tailf3731.ts.net/gigawhat/autopen/internal/githubapp"
	"forgejo.tailf3731.ts.net/gigawhat/autopen/internal/policy"
	"forgejo.tailf3731.ts.net/gigawhat/autopen/internal/session"
)

// requestDeadline bounds every GitHub call in the lifecycle (A-18: one 25 s
// per-request deadline, set at step 2; KPI 1: a definitive outcome ≤ 30 s).
const requestDeadline = 25 * time.Second

// seconds rounds a wait up to whole seconds, the A-13 retry-after form.
func seconds(d time.Duration) int {
	if d <= 0 {
		return 0
	}
	n := int(math.Ceil(d.Seconds()))
	if n < 1 {
		n = 1
	}
	return n
}

// handleRequests runs the POST /requests lifecycle (PLAN.md's 10-step
// table, REQ-32) and the pinned A-40 status map. Exactly one audit event
// on every terminal path except the no-session 302 and the CSRF 403
// (A-11).
func (s *Server) handleRequests(w http.ResponseWriter, r *http.Request) {
	t0 := time.Now()
	requestID := requestIDFrom(r)
	log := requestLog(r)
	// An unparseable body is handled by the CSRF check below, which fails
	// closed on the empty token.
	_ = r.ParseForm()

	// Step 1 — Authn (REQ-7): load the cookie, then re-verify the token
	// live; the cookie alone is never trusted.
	sess, err := session.Load(r, s.sessionKey)
	if err != nil {
		// Absent, tampered or expired: 302 to login, no audit (A-11).
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}
	user, err := s.gh.VerifyUser(r.Context(), sess.Token)
	if err != nil {
		if errors.Is(err, githubapp.ErrTokenInvalid) {
			// Revoked/invalid token (REQ-38): clear the cookie and send
			// the user back with a notice; no audit — no verified
			// requester (A-11).
			sess.Clear(w)
			http.Redirect(w, r, "/?notice=session_expired", http.StatusFound)
			return
		}
		// GitHub unreachable: the token was not rejected, so the session
		// stands, but no verified identity exists, so no audit (A-11).
		log.Warn("identity verification failed")
		http.Error(w, "503 Service Unavailable", http.StatusServiceUnavailable)
		return
	}

	// Step 1a — CSRF (REQ-37): mismatch → 403, no audit (A-11).
	if !session.CheckCSRF(sess.CSRF, r.FormValue("csrf")) {
		log.Warn("csrf check failed")
		http.Error(w, "403 Forbidden", http.StatusForbidden)
		return
	}

	// Step 1b — HTTP rate limit (A-15: 1 per 6 s, burst 5, consuming).
	if ok, wait := s.rl.HTTPCheck(user.ID); !ok {
		ev := s.newEvent(requestID, user, t0, r.FormValue("reason"), "")
		ev.Outcome = string(policy.OutcomeDenied)
		ev.Code = policy.CodeRateLimited
		ev.DecidedAt = time.Now()
		s.audit(&ev)
		secs := seconds(wait)
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		s.render(w, r, http.StatusTooManyRequests, pageResult,
			s.resultPage(sess, requestID, &ev, nil, "Rate limited", msgRateLimited(secs), secs))
		return
	}

	// Step 2 — Parse (REQ-3/A-16/A-43). The 25 s deadline (A-18) is set
	// here and bounds every subsequent GitHub call.
	ctx, cancel := context.WithTimeout(r.Context(), requestDeadline)
	defer cancel()

	ref, err := ParsePRURL(r.FormValue("pr_url"), s.cfg.GitHubWebHost)
	if err != nil {
		// 400 + form re-render with values preserved (A-40/A-11).
		ev := s.newEvent(requestID, user, t0, r.FormValue("reason"), "")
		ev.Outcome = string(policy.OutcomeDenied)
		ev.Code = policy.CodeInvalidRequest
		ev.DecidedAt = time.Now()
		s.audit(&ev)
		s.renderForm400(w, r, sess, msgInvalidURL(s.cfg.GitHubWebHost))
		return
	}
	reason := r.FormValue("reason")
	if !validateReason(reason) {
		ev := s.newEvent(requestID, user, t0, reason, ref.Owner+"/"+ref.Repo)
		ev.PRNumber = &ref.Number
		ev.PRURL = ref.URL
		ev.Outcome = string(policy.OutcomeDenied)
		ev.Code = policy.CodeInvalidRequest
		ev.DecidedAt = time.Now()
		s.audit(&ev)
		s.renderForm400(w, r, sess, msgInvalidReason())
		return
	}

	// The ordered walk (REQ-32/A-37): after each fetched fact, Decide;
	// stop at the first failing step. ev accumulates the A-19 fields each
	// step determines.
	in := policy.Input{
		User:          policy.User{Login: user.Login, ID: user.ID},
		RequireAuthor: s.cfg.RequireAuthor,
		AllowDrafts:   s.cfg.AllowDrafts,
	}
	ev := s.newEvent(requestID, user, t0, reason, ref.Owner+"/"+ref.Repo)
	ev.PRNumber = &ref.Number
	ev.PRURL = ref.URL

	// Step 3 — Installation (REQ-26, A-3).
	instID, found, err := s.gh.InstallationID(ctx, ref.Owner, ref.Repo)
	if err != nil {
		s.finishGitHub(w, r, log, sess, &ev, &ref, ctx, err, mapGitHubFailure)
		return
	}
	in.Installation = &policy.Installation{ID: instID, Installed: found}
	ev.InstallationFound = &found
	if found {
		ev.InstallationID = &instID
	}
	if d := policy.Decide(in); d.Outcome != policy.OutcomeApproved {
		s.finishDecision(w, r, log, sess, &ev, &ref, d)
		return
	}

	// Step 4 — PR state (REQ-27, A-49).
	pr, err := s.gh.FetchPR(ctx, ref.Owner, ref.Repo, ref.Number)
	if err != nil {
		var apiErr *githubapp.APIError
		if errors.As(err, &apiErr) && apiErr.Status == http.StatusNotFound {
			// A-49: every 404 — a missing number, a closed PR, an
			// invisible repo — is PR_NOT_OPEN; no PR-existence leakage.
			ev.Outcome = string(policy.OutcomeDenied)
			ev.Code = policy.CodePRNotOpen
			ev.DecidedAt = time.Now()
			s.audit(&ev)
			s.render(w, r, http.StatusOK, pageResult,
				s.resultPage(sess, requestID, &ev, &ref, "Request denied", msgPRNotOpen(ref.Number), 0))
			return
		}
		s.finishGitHub(w, r, log, sess, &ev, &ref, ctx, err, mapGitHubFailure)
		return
	}
	in.PR = &policy.PR{
		Number:  pr.Number,
		Title:   pr.Title,
		State:   pr.State,
		HeadSHA: pr.HeadSHA,
		Draft:   pr.Draft,
		Author:  policy.User{Login: pr.Author.Login, ID: pr.Author.ID},
	}
	ev.PRHeadSHA = pr.HeadSHA
	ev.PRTitle = pr.Title
	// Step 5 — Author (REQ-4): no call of its own; Decide evaluates it
	// from the step-4 PR.
	if d := policy.Decide(in); d.Outcome != policy.OutcomeApproved {
		s.finishDecision(w, r, log, sess, &ev, &ref, d)
		return
	}

	// Step 6 — Permission (REQ-28, A-7/A-12).
	rawLevel, found, err := s.gh.CheckWriteAccess(ctx, ref.Owner, ref.Repo, user.Login, s.cfg.PermissionAffiliation)
	if err != nil {
		s.finishGitHub(w, r, log, sess, &ev, &ref, ctx, err, mapGitHubFailure)
		return
	}
	level, ok := policy.ParsePermission(rawLevel)
	if !ok {
		level = policy.PermissionNone
	}
	in.Permission = &policy.PermissionCheck{Level: level, Found: found}
	ev.PermissionEvidence = &audit.PermissionEvidence{WriteFound: found && policy.AllowsWrite(level), Level: rawLevel}
	if d := policy.Decide(in); d.Outcome != policy.OutcomeApproved {
		s.finishDecision(w, r, log, sess, &ev, &ref, d)
		return
	}

	// Step 7 — Idempotency (REQ-29, A-5/A-44).
	slug, err := s.gh.AppSlug(ctx)
	if err != nil {
		s.finishGitHub(w, r, log, sess, &ev, &ref, ctx, err, mapGitHubFailure)
		return
	}
	reviews, err := s.gh.ListAppReviews(ctx, ref.Owner, ref.Repo, ref.Number)
	if err != nil {
		s.finishGitHub(w, r, log, sess, &ev, &ref, ctx, err, mapGitHubFailure)
		return
	}
	prior := policy.ClassifyPrior(toPolicyReviews(reviews), slug, githubapp.ReviewMarkerLine, in.PR.HeadSHA)
	in.Prior = &prior
	priorState := string(prior.State)
	ev.PriorApproval = &priorState
	if d := policy.Decide(in); d.Outcome != policy.OutcomeApproved {
		s.finishDecision(w, r, log, sess, &ev, &ref, d)
		return
	}

	// Step 8 — Cooldowns (A-13): check both windows without consuming.
	repoKey := ref.Owner + "/" + ref.Repo
	userOK, userWait := s.rl.CheckUser(user.ID)
	repoOK, repoWait := s.rl.CheckRepo(repoKey)
	var retry time.Duration
	if !userOK {
		retry = userWait
	}
	if !repoOK && repoWait > retry {
		retry = repoWait
	}
	in.Cooldowns = &policy.Cooldowns{UserOK: userOK, RepoOK: repoOK, RetryAfter: retry}
	if d := policy.Decide(in); d.Outcome != policy.OutcomeApproved {
		s.finishDecision(w, r, log, sess, &ev, &ref, d)
		return
	}
	// The final call (A-37): every slot is present, so a non-passing
	// result is a denial; a passing incomplete walk cannot occur.
	d := policy.Decide(in)
	if d.Outcome != policy.OutcomeApproved || !d.Complete {
		if d.Outcome == policy.OutcomeDenied {
			s.finishDecision(w, r, log, sess, &ev, &ref, d)
		} else {
			s.finishGitHub(w, r, log, sess, &ev, &ref, ctx, errors.New("incomplete decision"), mapGitHubFailure)
		}
		return
	}

	// Step 9 — Approve (REQ-31, A-13/A-17): take both windows, then post
	// the review pinned to the step-4 head SHA.
	if !s.rl.ConsumeUser(user.ID) || !s.rl.ConsumeRepo(repoKey) {
		// A concurrent take left no token (REQ-34): COOLDOWN, never
		// approve (A-13).
		_, wu := s.rl.CheckUser(user.ID)
		_, wr := s.rl.CheckRepo(repoKey)
		retry := wu
		if wr > retry {
			retry = wr
		}
		ev.Outcome = string(policy.OutcomeDenied)
		ev.Code = policy.CodeCooldown
		ev.DecidedAt = time.Now()
		s.audit(&ev)
		secs := seconds(retry)
		s.render(w, r, http.StatusOK, pageResult,
			s.resultPage(sess, requestID, &ev, &ref, "Request denied", msgCooldown(secs), secs))
		return
	}
	body := githubapp.BuildReviewBody(user.Login, reason, requestID)
	reviewURL, err := s.gh.Approve(ctx, ref.Owner, ref.Repo, ref.Number, in.PR.HeadSHA, body)
	completedAt := time.Now()
	ev.GitHubCompletedAt = &completedAt
	if err != nil {
		f := approveFailure(ctx, err)
		ev.ErrorDetail = f.detail
		ev.Outcome = string(policy.OutcomeError)
		ev.Code = policy.CodeError
		ev.DecidedAt = time.Now()
		s.audit(&ev)
		s.render(w, r, http.StatusOK, pageResult,
			s.resultPage(sess, requestID, &ev, &ref, "Request failed", f.msg, 0))
		return
	}

	// Step 10 — the APPROVED terminal (REQ-5/8/A-10).
	ev.Outcome = string(policy.OutcomeApproved)
	ev.Code = policy.CodeApproved
	ev.ReviewURL = reviewURL
	ev.DecidedAt = time.Now()
	s.audit(&ev)
	staleHint := ""
	if in.Prior != nil && in.Prior.State == policy.PriorStale {
		staleHint = msgStaleHint
	}
	s.render(w, r, http.StatusOK, pageSuccess, s.successPage(sess, requestID, reviewURL, &ref, staleHint))
}

// newEvent seeds the audit event with the fields every audited path
// carries (A-19).
func (s *Server) newEvent(requestID string, user githubapp.User, t0 time.Time, reason, repo string) audit.Event {
	return audit.Event{
		RequestID:      requestID,
		RequesterLogin: user.Login,
		RequesterID:    user.ID,
		Reason:         reason,
		Repo:           repo,
		ReceivedAt:     t0,
	}
}

// audit writes the one event for the request (REQ-19) and records the
// A-46 outcome counter.
func (s *Server) audit(ev *audit.Event) {
	s.au.Emit(*ev)
	s.m.outcome(string(ev.Code))
}

// renderForm400 re-renders the form with the pinned error and the
// submitted values preserved (A-40/A-11).
func (s *Server) renderForm400(w http.ResponseWriter, r *http.Request, sess *session.Session, msg string) {
	s.render(w, r, http.StatusBadRequest, pageForm,
		s.formPage(sess, "", r.FormValue("pr_url"), r.FormValue("reason"), msg))
}

// failure is a failed GitHub call mapped to its ERROR terminal: the pinned
// error_detail (REQ-33/PLAN.md failure-mapping table) and the user-facing
// message.
type failure struct {
	detail *audit.ErrorDetail
	msg    string
}

// mapGitHubFailure maps a failed GitHub call: timeout vs API error (status,
// X-GitHub-Request-Id, Retry-After) vs the truncated lookup (A-12).
func mapGitHubFailure(ctx context.Context, err error) failure {
	if errors.Is(err, context.DeadlineExceeded) {
		return failure{detail: &audit.ErrorDetail{Detail: "timeout"}, msg: msgTimeout()}
	}
	if errors.Is(err, githubapp.ErrLookupTruncated) {
		// No GitHub status: the cap is local (A-12).
		return failure{
			detail: &audit.ErrorDetail{Detail: "permission_lookup_truncated"},
			msg:    msgAPIError(http.StatusInternalServerError),
		}
	}
	var apiErr *githubapp.APIError
	if errors.As(err, &apiErr) {
		d := &audit.ErrorDetail{
			Detail:          "api_error",
			GitHubStatus:    &apiErr.Status,
			GitHubRequestID: apiErr.RequestID,
		}
		var secs int
		if apiErr.RetryAfter > 0 {
			secs = seconds(apiErr.RetryAfter)
			d.RetryAfter = &secs
		}
		if (apiErr.Status == http.StatusForbidden || apiErr.Status == http.StatusTooManyRequests) && apiErr.RetryAfter > 0 {
			return failure{d, msgRateLimitError(secs)}
		}
		return failure{d, msgAPIError(apiErr.Status)}
	}
	// A non-API failure C4 left as a plain error (a transport error, or a
	// missing installation): no HTTP status to report.
	return failure{detail: &audit.ErrorDetail{Detail: "api_error"}, msg: msgAPIError(http.StatusInternalServerError)}
}

// approveFailure is mapGitHubFailure with the A-17 head-moved mapping: a
// 404/422 from Approve means the head moved between the step-4 fetch and
// the approve call.
func approveFailure(ctx context.Context, err error) failure {
	f := mapGitHubFailure(ctx, err)
	var apiErr *githubapp.APIError
	if errors.As(err, &apiErr) &&
		(apiErr.Status == http.StatusNotFound || apiErr.Status == http.StatusUnprocessableEntity) {
		f = failure{detail: &audit.ErrorDetail{Detail: "commit_moved"}, msg: msgCommitMoved()}
	}
	return f
}

// denialMessage is the A-52 pinned message for the policy denials that
// finishDecision renders with data. ALREADY_APPROVED and COOLDOWN carry
// values Decide returns (ShortSHA, RetryAfter) and are overridden there.
func denialMessage(code policy.Code, ev *audit.Event, ref *PRRef) string {
	switch code {
	case policy.CodeNotInstalled:
		return msgNotInstalled(ev.Repo)
	case policy.CodeNoWriteAccess:
		level := ""
		if ev.PermissionEvidence != nil {
			level = ev.PermissionEvidence.Level
		}
		return msgNoWriteAccess(ev.RequesterLogin, level)
	case policy.CodePRNotOpen:
		n := 0
		if ref != nil {
			n = ref.Number
		}
		return msgPRNotOpen(n)
	case policy.CodeNotAuthor:
		return msgNotAuthor()
	default:
		return "The request could not be completed. Please try again."
	}
}

// finishDecision renders a policy denial (200 result page, A-40) and
// emits the audit event.
func (s *Server) finishDecision(w http.ResponseWriter, r *http.Request, log *slog.Logger, sess *session.Session, ev *audit.Event, ref *PRRef, d policy.Decision) {
	ev.Outcome = string(d.Outcome)
	ev.Code = d.Code
	ev.DecidedAt = time.Now()
	s.audit(ev)
	retry := 0
	msg := denialMessage(d.Code, ev, ref)
	switch d.Code {
	case policy.CodeAlreadyApproved:
		msg = msgAlreadyApproved(d.ShortSHA)
	case policy.CodeCooldown:
		retry = seconds(d.RetryAfter)
		msg = msgCooldown(retry)
	}
	s.render(w, r, http.StatusOK, pageResult, s.resultPage(sess, requestIDFrom(r), ev, ref, "Request denied", msg, retry))
}

// finishGitHub renders an ERROR result (200, A-40) for a failed GitHub
// call and emits the audit event with the pinned error_detail (REQ-33).
func (s *Server) finishGitHub(w http.ResponseWriter, r *http.Request, log *slog.Logger, sess *session.Session, ev *audit.Event, ref *PRRef, ctx context.Context, err error,
	mapErr func(context.Context, error) failure) {
	f := mapErr(ctx, err)
	ev.ErrorDetail = f.detail
	ev.Outcome = string(policy.OutcomeError)
	ev.Code = policy.CodeError
	ev.DecidedAt = time.Now()
	s.audit(ev)
	s.render(w, r, http.StatusOK, pageResult,
		s.resultPage(sess, requestIDFrom(r), ev, ref, "Request failed", f.msg, 0))
}

// toPolicyReviews maps the GitHub reviews to the decision-input shape (C5).
func toPolicyReviews(reviews []githubapp.Review) []policy.Review {
	out := make([]policy.Review, 0, len(reviews))
	for _, rv := range reviews {
		out = append(out, policy.Review{
			CommitID:    rv.CommitID,
			Body:        rv.Body,
			AuthorLogin: rv.AuthorLogin,
			AuthorType:  rv.AuthorType,
		})
	}
	return out
}
