// Copyright 2026 The autopen Authors
// SPDX-License-Identifier: Apache-2.0

package web

import (
	"crypto/subtle"
	"errors"
	"net/http"

	"forgejo.tailf3731.ts.net/gigawhat/autopen/internal/githubapp"
	"forgejo.tailf3731.ts.net/gigawhat/autopen/internal/session"
)

// handleCallback completes the A-1 OAuth web flow (PLAN.md HTTP table):
//
//	?error=access_denied            → 200 friendly page, no session
//	state mismatch or absent        → 400 error page, no session (REQ-37)
//	token exchange / verify failure → 400 error page; 401 → 200 friendly
//	                                page, no session (REQ-38)
//	success                         → session (8 h TTL), state cleared, 302 /
//
// No audit event on any path (A-11: no verified requester, or no break-glass
// request).
func (s *Server) handleCallback(w http.ResponseWriter, r *http.Request) {
	log := requestLog(r)
	q := r.URL.Query()

	if q.Get("error") != "" {
		session.ClearState(w)
		s.render(w, r, http.StatusOK, pageNotice, noticeData{Heading: "Sign-in cancelled", Message: msgSigninCancelled})
		return
	}
	if !s.stateValid(r) {
		session.ClearState(w)
		s.render(w, r, http.StatusBadRequest, pageNotice, noticeData{Heading: "Sign-in failed", Message: msgSigninFailed})
		return
	}
	code := q.Get("code")
	if code == "" {
		session.ClearState(w)
		s.render(w, r, http.StatusBadRequest, pageNotice, noticeData{Heading: "Sign-in failed", Message: msgSigninFailed})
		return
	}

	token, err := s.gh.ExchangeCode(r.Context(), code)
	if err != nil {
		log.Warn("oauth code exchange failed", "error", err)
		session.ClearState(w)
		s.render(w, r, http.StatusBadRequest, pageNotice, noticeData{Heading: "Sign-in failed", Message: msgSigninFailed})
		return
	}
	user, err := s.gh.VerifyUser(r.Context(), token)
	if err != nil {
		session.ClearState(w)
		if errors.Is(err, githubapp.ErrTokenInvalid) {
			// 401: a revoked/invalid token — a friendly page, no session
			// (REQ-38).
			s.render(w, r, http.StatusOK, pageNotice, noticeData{Heading: "Sign-in failed", Message: msgSessionExpired})
			return
		}
		log.Warn("github user verification failed")
		s.render(w, r, http.StatusBadRequest, pageNotice, noticeData{Heading: "Sign-in failed", Message: msgSigninFailed})
		return
	}

	sess, err := session.New(user.Login, user.ID, token, s.sessionKey)
	if err != nil {
		http.Error(w, "500 Internal Server Error", http.StatusInternalServerError)
		return
	}
	sess.Set(w)
	session.ClearState(w)
	http.Redirect(w, r, "/", http.StatusFound)
}

// stateValid applies the REQ-37/A-21 state checks: the sealed state cookie
// must exist, decrypt, and match ?state in constant time. C3's
// ValidateState does not compare the query param; C8 does.
func (s *Server) stateValid(r *http.Request) bool {
	cookie, err := r.Cookie(session.StateCookieName)
	if err != nil {
		return false
	}
	if err := session.ValidateState(cookie.Value, s.sessionKey); err != nil {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(r.URL.Query().Get("state"))) == 1
}
