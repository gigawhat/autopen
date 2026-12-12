// Copyright 2026 The autopen Authors
// SPDX-License-Identifier: Apache-2.0

package policy

import "testing"

func TestParsePermission(t *testing.T) {
	cases := []struct {
		raw  string
		want Permission
		ok   bool
	}{
		// All six levels, GitHub's lowercase casing (C4 returns lowercased).
		{"none", PermissionNone, true},
		{"read", PermissionRead, true},
		{"triage", PermissionTriage, true},
		{"write", PermissionWrite, true},
		{"maintain", PermissionMaintain, true},
		{"admin", PermissionAdmin, true},
		// Case-insensitivity (A-4).
		{"NONE", PermissionNone, true},
		{"READ", PermissionRead, true},
		{"TRIAGE", PermissionTriage, true},
		{"WRITE", PermissionWrite, true},
		{"MAINTAIN", PermissionMaintain, true},
		{"ADMIN", PermissionAdmin, true},
		{"Write", PermissionWrite, true},
		{"Admin", PermissionAdmin, true},
		// Empty / unknown values: not a collaborator level.
		{"", PermissionNone, false},
		{" ", PermissionNone, false},
		{"owner", PermissionNone, false},
		{"push", PermissionNone, false},
		{"write ", PermissionNone, false},
	}
	for _, tc := range cases {
		got, ok := ParsePermission(tc.raw)
		if got != tc.want || ok != tc.ok {
			t.Errorf("ParsePermission(%q) = (%v, %v), want (%v, %v)", tc.raw, got, ok, tc.want, tc.ok)
		}
	}
}

func TestAllowsWrite(t *testing.T) {
	cases := []struct {
		p    Permission
		want bool
	}{
		{PermissionNone, false},
		{PermissionRead, false},
		{PermissionTriage, false},
		{PermissionWrite, true},
		{PermissionMaintain, true},
		{PermissionAdmin, true},
		{Permission(-1), false},
		{Permission(64), false},
	}
	for _, tc := range cases {
		if got := AllowsWrite(tc.p); got != tc.want {
			t.Errorf("AllowsWrite(%d) = %v, want %v", tc.p, got, tc.want)
		}
	}
}
