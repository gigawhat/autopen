// Copyright 2026 The autopen Authors
// SPDX-License-Identifier: Apache-2.0

package web

import (
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// PRRef is the canonical pull-request reference (PLAN.md A-43): lowercase
// owner, no userinfo or port. One normalized identity for GitHub calls,
// the audit pr_url and the repo rate key.
type PRRef struct {
	Owner  string
	Repo   string
	Number int
	URL    string // https://{webHost}/{owner}/{repo}/pull/{n}
}

// Parse errors, one per invalid class (REQ-52 table target).
var (
	errUnparseable = errors.New("pr url: not a valid URL")
	errScheme      = errors.New("pr url: must use https")
	errHost        = errors.New("pr url: host does not match the configured GitHub host")
	errPath        = errors.New("pr url: path must be /{owner}/{repo}/pull/{n}")
	errNumber      = errors.New("pr url: number must be between 1 and 9999999999")
)

// ownerPattern and repoPattern are the pinned shapes (PLAN.md data model).
var (
	ownerPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,37}[a-z0-9])?$`)
	repoPattern  = regexp.MustCompile(`^[a-z0-9._-]{1,100}$`)
)

// maxPRNumber pins the PR-number bound (PLAN.md data model).
const maxPRNumber = 9999999999

// reasonMinRunes and reasonMaxRunes pin the reason field (REQ-3).
const (
	reasonMinRunes = 10
	reasonMaxRunes = 5000
)

// ParsePRURL parses raw into a canonical PRRef (REQ-3, A-16/A-43). It is
// pure — the REQ-52 table target. webHost is the A-16 web origin
// (https://github.com for public GitHub, or https://<host> for GHES); the
// PR URL host must equal it case-insensitively, and may not carry
// userinfo or a different port.
func ParsePRURL(raw, webHost string) (PRRef, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return PRRef{}, errUnparseable
	}
	if u.Scheme != "https" {
		return PRRef{}, errScheme
	}
	want, err := url.Parse(webHost)
	// The A-16-derived web origin is host-only (https://<host>); a
	// path-bearing origin is a contract-violating input and fails closed
	// rather than matching on a partial origin.
	if err != nil || want.Scheme != "https" || want.Host == "" || want.Path != "" {
		return PRRef{}, errHost
	}
	// u.Host includes a port when one is present; a port that does not
	// match the configured web host is a host mismatch, and userinfo is
	// never accepted (A-43).
	if u.User != nil || u.Host == "" || !strings.EqualFold(u.Host, want.Host) {
		return PRRef{}, errHost
	}
	segments := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(segments) != 4 || segments[2] != "pull" ||
		!ownerPattern.MatchString(segments[0]) || !repoPattern.MatchString(segments[1]) {
		return PRRef{}, errPath
	}
	number, err := strconv.Atoi(segments[3])
	if err != nil || number < 1 || number > maxPRNumber {
		return PRRef{}, errNumber
	}
	// Canonical form (A-43): the configured web host, lowercased, with the
	// parsed (already lowercase) path and the parsed number.
	origin := "https://" + strings.ToLower(want.Host)
	ref := PRRef{Owner: segments[0], Repo: segments[1], Number: number}
	ref.URL = origin + "/" + segments[0] + "/" + segments[1] + "/pull/" + strconv.Itoa(number)
	return ref, nil
}

// validateReason applies REQ-3's bound: 10–5000 characters, counted in
// runes so multibyte text is measured as the user sees it.
func validateReason(reason string) bool {
	n := utf8.RuneCountInString(reason)
	return n >= reasonMinRunes && n <= reasonMaxRunes
}
