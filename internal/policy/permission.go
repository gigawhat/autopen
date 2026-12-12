// Copyright 2026 The autopen Authors
// SPDX-License-Identifier: Apache-2.0

package policy

import "strings"

var permissionLevels = map[string]Permission{
	"none":     PermissionNone,
	"read":     PermissionRead,
	"triage":   PermissionTriage,
	"write":    PermissionWrite,
	"maintain": PermissionMaintain,
	"admin":    PermissionAdmin,
}

// ParsePermission maps a raw GitHub permission value to the abstract level
// (A-4); ok is false for an empty or unknown value.
func ParsePermission(raw string) (Permission, bool) {
	p, ok := permissionLevels[strings.ToLower(raw)]
	return p, ok
}

// AllowsWrite reports whether the level may break glass: WRITE, MAINTAIN
// and ADMIN pass; TRIAGE, READ and NONE deny (A-7). Out-of-range values
// fail closed.
func AllowsWrite(p Permission) bool {
	switch p {
	case PermissionWrite, PermissionMaintain, PermissionAdmin:
		return true
	default:
		return false
	}
}
