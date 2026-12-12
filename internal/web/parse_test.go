// Copyright 2026 The autopen Authors
// SPDX-License-Identifier: Apache-2.0

package web

import (
	"strings"
	"testing"
)

// TestParsePRURL is the REQ-52 table: every valid and invalid class of the
// pinned URL form https://{webHost}/{owner}/{repo}/pull/{n}.
func TestParsePRURL(t *testing.T) {
	const webHost = "https://github.com"

	valid := []struct {
		name string
		raw  string
		want PRRef
	}{
		{
			name: "canonical",
			raw:  "https://github.com/owner/repo/pull/42",
			want: PRRef{Owner: "owner", Repo: "repo", Number: 42, URL: "https://github.com/owner/repo/pull/42"},
		},
		{
			name: "numeric owner and repo",
			raw:  "https://github.com/123/abc/pull/7",
			want: PRRef{Owner: "123", Repo: "abc", Number: 7, URL: "https://github.com/123/abc/pull/7"},
		},
		{
			name: "uppercase host lowercased, case-insensitive match",
			raw:  "https://GITHUB.com/owner/repo/pull/7",
			want: PRRef{Owner: "owner", Repo: "repo", Number: 7, URL: "https://github.com/owner/repo/pull/7"},
		},
		{
			name: "trailing slash trimmed",
			raw:  "https://github.com/owner/repo/pull/7/",
			want: PRRef{Owner: "owner", Repo: "repo", Number: 7, URL: "https://github.com/owner/repo/pull/7"},
		},
		{
			name: "number leading zeros normalized",
			raw:  "https://github.com/owner/repo/pull/042",
			want: PRRef{Owner: "owner", Repo: "repo", Number: 42, URL: "https://github.com/owner/repo/pull/42"},
		},
		{
			name: "max number",
			raw:  "https://github.com/owner/repo/pull/9999999999",
			want: PRRef{Owner: "owner", Repo: "repo", Number: 9999999999, URL: "https://github.com/owner/repo/pull/9999999999"},
		},
		{
			name: "owner length boundary 39 (pattern max)",
			raw:  "https://github.com/" + strings.Repeat("a", 38) + "b/repo/pull/1",
			want: PRRef{Owner: strings.Repeat("a", 38) + "b", Repo: "repo", Number: 1, URL: "https://github.com/" + strings.Repeat("a", 38) + "b/repo/pull/1"},
		},
		{
			name: "repo length boundary 100",
			raw:  "https://github.com/owner/" + strings.Repeat("r", 100) + "/pull/1",
			want: PRRef{Owner: "owner", Repo: strings.Repeat("r", 100), Number: 1, URL: "https://github.com/owner/" + strings.Repeat("r", 100) + "/pull/1"},
		},
		{
			name: "ghes host matches configured ghes web host",
			raw:  "https://ghe.example/owner/repo/pull/9",
			want: PRRef{Owner: "owner", Repo: "repo", Number: 9, URL: "https://ghe.example/owner/repo/pull/9"},
		},
	}
	for _, tc := range valid {
		tc := tc
		web := webHost
		if tc.name == "ghes host matches configured ghes web host" {
			web = "https://ghe.example"
		}
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParsePRURL(tc.raw, web)
			if err != nil {
				t.Fatalf("ParsePRURL(%q) error = %v, want nil", tc.raw, err)
			}
			if got != tc.want {
				t.Errorf("ParsePRURL(%q) = %+v, want %+v", tc.raw, got, tc.want)
			}
		})
	}

	invalid := []struct {
		name    string
		raw     string
		wantErr error
	}{
		{"empty", "", errScheme},
		{"not a URL", "://no-scheme", errUnparseable},
		{"control character", "https://github.com/ow\x7fner/repo/pull/1", errUnparseable},
		{"http scheme", "http://github.com/owner/repo/pull/1", errScheme},
		{"schemeless", "github.com/owner/repo/pull/1", errScheme},
		{"ftp scheme", "ftp://github.com/owner/repo/pull/1", errScheme},
		{"different host", "https://gitlab.com/owner/repo/pull/1", errHost},
		{"subdomain of host", "https://www.github.com/owner/repo/pull/1", errHost},
		{"host with port", "https://github.com:443/owner/repo/pull/1", errHost},
		{"userinfo", "https://user:pass@github.com/owner/repo/pull/1", errHost},
		{"missing path", "https://github.com", errPath},
		{"path too short", "https://github.com/owner/repo", errPath},
		{"path too long", "https://github.com/owner/repo/pull/1/extra", errPath},
		{"wrong middle segment", "https://github.com/owner/repo/issues/1", errPath},
		{"uppercase owner", "https://github.com/Owner/repo/pull/1", errPath},
		{"owner too long", "https://github.com/" + strings.Repeat("a", 40) + "/repo/pull/1", errPath},
		{"owner leading hyphen", "https://github.com/-owner/repo/pull/1", errPath},
		{"owner trailing hyphen", "https://github.com/owner-/repo/pull/1", errPath},
		{"repo too long", "https://github.com/owner/" + strings.Repeat("r", 101) + "/pull/1", errPath},
		{"empty owner", "https://github.com//repo/pull/1", errPath},
		{"empty repo", "https://github.com/owner//pull/1", errPath},
		{"number zero", "https://github.com/owner/repo/pull/0", errNumber},
		{"number negative", "https://github.com/owner/repo/pull/-1", errNumber},
		{"number too big", "https://github.com/owner/repo/pull/10000000000", errNumber},
		{"number not a number", "https://github.com/owner/repo/pull/abc", errNumber},
		{"number empty (trailing slash)", "https://github.com/owner/repo/pull/", errPath},
		{"web host with path", "https://github.com/owner/repo/pull/1", nil}, // handled below
	}
	for _, tc := range invalid {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			if tc.raw == "https://github.com/owner/repo/pull/1" {
				// A web host carrying a path is not a parseable host origin:
				// the match must fail as a host mismatch, not a panic.
				_, err := ParsePRURL(tc.raw, "https://github.com/api/v3")
				if err == nil {
					t.Fatal("ParsePRURL with a path-bearing web host: error = nil, want host mismatch")
				}
				return
			}
			_, err := ParsePRURL(tc.raw, webHost)
			if err != tc.wantErr {
				t.Errorf("ParsePRURL(%q) error = %v, want %v", tc.raw, err, tc.wantErr)
			}
		})
	}
}

// TestValidateReason is the REQ-3 reason bound: 10–5000 runes.
func TestValidateReason(t *testing.T) {
	cases := []struct {
		name   string
		reason string
		want   bool
	}{
		{"empty", "", false},
		{"nine runes", strings.Repeat("a", 9), false},
		{"ten runes", strings.Repeat("a", 10), true},
		{"boundary low multibyte", strings.Repeat("日", 10), true},
		{"multibyte counts as runes", strings.Repeat("日", 9), false},
		{"mid", strings.Repeat("a", 1000), true},
		{"boundary high", strings.Repeat("a", 5000), true},
		{"over", strings.Repeat("a", 5001), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := validateReason(tc.reason); got != tc.want {
				t.Errorf("validateReason(%q) = %v, want %v", tc.reason, got, tc.want)
			}
		})
	}
}
