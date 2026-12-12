// Copyright 2026 The autopen Authors
// SPDX-License-Identifier: Apache-2.0

package audit

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"

	"forgejo.tailf3731.ts.net/gigawhat/autopen/internal/policy"
)

// emitToJSON renders ev once through a JSON handler and returns the single
// line as a parsed object. It fails the test if Emit wrote more or fewer
// than one line (REQ-19) or the line contains a null value (A-39).
func emitToJSON(t *testing.T, ev Event) map[string]any {
	t.Helper()
	var buf bytes.Buffer
	NewEmitter(slog.New(slog.NewJSONHandler(&buf, nil))).Emit(ev)
	lines := strings.Split(strings.TrimSuffix(buf.String(), "\n"), "\n")
	if len(lines) != 1 || lines[0] == "" {
		t.Fatalf("Emit wrote %d line(s), want exactly 1: %q", len(lines), buf.String())
	}
	if strings.Contains(lines[0], "null") {
		t.Fatalf("line renders a null value: %s", lines[0])
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &got); err != nil {
		t.Fatalf("line is not valid JSON: %v (%s)", err, lines[0])
	}
	return got
}

// assertEvent compares field-by-field against the exact example values
// (A-39): the handler's own time stamp is the only non-deterministic key.
func assertEvent(t *testing.T, got, want map[string]any) {
	t.Helper()
	if _, ok := got["time"]; !ok {
		t.Fatalf("handler time wrapper missing: %v", got)
	}
	delete(got, "time")
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("event mismatch:\n got  %v\n want %v", got, want)
	}
}

func intPtr(v int) *int              { return &v }
func int64Ptr(v int64) *int64        { return &v }
func boolPtr(v bool) *bool           { return &v }
func strPtr(v string) *string        { return &v }
func timePtr(v time.Time) *time.Time { return &v }

// PLAN.md §Audit event — example 1: APPROVED, all fields.
func TestEmitApproved(t *testing.T) {
	completed := time.Date(2026, 12, 10, 12, 0, 1, 5e8, time.UTC)
	ev := Event{
		RequestID:          "3f2a9c1b8e4d0a5f6c7b8e9d0a1b2c3d",
		RequesterLogin:     "alice",
		RequesterID:        1001,
		Repo:               "acme/payments",
		PRNumber:           intPtr(42),
		PRURL:              "https://github.com/acme/payments/pull/42",
		PRHeadSHA:          "9d0e1f2a3b4c5d6e7f8091a2b3c4d5e6f7a8b9c0",
		PRTitle:            "Fix charge rollback",
		Reason:             "Incident INC-123: rolling back a bad deploy",
		InstallationFound:  boolPtr(true),
		InstallationID:     int64Ptr(9001),
		PermissionEvidence: &PermissionEvidence{WriteFound: true, Level: "write"},
		PriorApproval:      strPtr("none"),
		Outcome:            "APPROVED",
		Code:               policy.CodeApproved,
		ReviewURL:          "https://github.com/acme/payments/pull/42#pullreview-77",
		ReceivedAt:         time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC),
		DecidedAt:          time.Date(2026, 12, 10, 12, 0, 1, 2e8, time.UTC),
		GitHubCompletedAt:  timePtr(completed),
	}
	assertEvent(t, emitToJSON(t, ev), map[string]any{
		"level":               "INFO",
		"msg":                 "break_glass",
		"request_id":          "3f2a9c1b8e4d0a5f6c7b8e9d0a1b2c3d",
		"requester_login":     "alice",
		"requester_id":        float64(1001),
		"repo":                "acme/payments",
		"pr_number":           float64(42),
		"pr_url":              "https://github.com/acme/payments/pull/42",
		"pr_head_sha":         "9d0e1f2a3b4c5d6e7f8091a2b3c4d5e6f7a8b9c0",
		"pr_title":            "Fix charge rollback",
		"reason":              "Incident INC-123: rolling back a bad deploy",
		"installation_found":  true,
		"installation_id":     float64(9001),
		"permission_evidence": map[string]any{"write_found": true, "level": "write"},
		"prior_approval":      "none",
		"outcome":             "APPROVED",
		"code":                "APPROVED",
		"review_url":          "https://github.com/acme/payments/pull/42#pullreview-77",
		"received_at":         "2026-12-10T12:00:00Z",
		"decided_at":          "2026-12-10T12:00:01.2Z",
		"github_completed_at": "2026-12-10T12:00:01.5Z",
	})
}

// PLAN.md §Audit event — example 2: NO_WRITE_ACCESS. prior_approval,
// review_url, error_detail and github_completed_at are unset and must be
// absent; write_found=false must still be present (A-39: booleans are not
// zero-omitted).
func TestEmitNoWriteAccess(t *testing.T) {
	ev := Event{
		RequestID:          "aa11bb22cc33dd44ee55ff6677889900",
		RequesterLogin:     "bob",
		RequesterID:        1002,
		Repo:               "acme/payments",
		PRNumber:           intPtr(42),
		PRURL:              "https://github.com/acme/payments/pull/42",
		PRHeadSHA:          "9d0e1f2a3b4c5d6e7f8091a2b3c4d5e6f7a8b9c0",
		PRTitle:            "Fix charge rollback",
		Reason:             "Incident INC-123: rolling back a bad deploy",
		InstallationFound:  boolPtr(true),
		InstallationID:     int64Ptr(9001),
		PermissionEvidence: &PermissionEvidence{WriteFound: false, Level: "read"},
		Outcome:            "DENIED",
		Code:               policy.CodeNoWriteAccess,
		ReceivedAt:         time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC),
		DecidedAt:          time.Date(2026, 12, 10, 12, 0, 0, 9e8, time.UTC),
	}
	assertEvent(t, emitToJSON(t, ev), map[string]any{
		"level":               "INFO",
		"msg":                 "break_glass",
		"request_id":          "aa11bb22cc33dd44ee55ff6677889900",
		"requester_login":     "bob",
		"requester_id":        float64(1002),
		"repo":                "acme/payments",
		"pr_number":           float64(42),
		"pr_url":              "https://github.com/acme/payments/pull/42",
		"pr_head_sha":         "9d0e1f2a3b4c5d6e7f8091a2b3c4d5e6f7a8b9c0",
		"pr_title":            "Fix charge rollback",
		"reason":              "Incident INC-123: rolling back a bad deploy",
		"installation_found":  true,
		"installation_id":     float64(9001),
		"permission_evidence": map[string]any{"write_found": false, "level": "read"},
		"outcome":             "DENIED",
		"code":                "NO_WRITE_ACCESS",
		"received_at":         "2026-12-10T12:00:00Z",
		"decided_at":          "2026-12-10T12:00:00.9Z",
	})
}

// PLAN.md §Audit event — example 3: ERROR (GitHub 429 during approve).
// error_detail and github_completed_at are present; review_url is absent.
func TestEmitError(t *testing.T) {
	completed := time.Date(2026, 12, 10, 12, 0, 6, 1e8, time.UTC)
	ev := Event{
		RequestID:          "0f1e2d3c4b5a69788796a5b4c3d2e1f0",
		RequesterLogin:     "alice",
		RequesterID:        1001,
		Repo:               "acme/payments",
		PRNumber:           intPtr(42),
		PRURL:              "https://github.com/acme/payments/pull/42",
		PRHeadSHA:          "9d0e1f2a3b4c5d6e7f8091a2b3c4d5e6f7a8b9c0",
		PRTitle:            "Fix charge rollback",
		Reason:             "Incident INC-123: rolling back a bad deploy",
		InstallationFound:  boolPtr(true),
		InstallationID:     int64Ptr(9001),
		PermissionEvidence: &PermissionEvidence{WriteFound: true, Level: "write"},
		PriorApproval:      strPtr("none"),
		Outcome:            "ERROR",
		Code:               policy.CodeError,
		ErrorDetail: &ErrorDetail{
			GitHubStatus:    intPtr(429),
			GitHubRequestID: "ABCDEF-...",
			RetryAfter:      intPtr(45),
			Detail:          "api_error",
		},
		ReceivedAt:        time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC),
		DecidedAt:         completed,
		GitHubCompletedAt: timePtr(completed),
	}
	assertEvent(t, emitToJSON(t, ev), map[string]any{
		"level":               "INFO",
		"msg":                 "break_glass",
		"request_id":          "0f1e2d3c4b5a69788796a5b4c3d2e1f0",
		"requester_login":     "alice",
		"requester_id":        float64(1001),
		"repo":                "acme/payments",
		"pr_number":           float64(42),
		"pr_url":              "https://github.com/acme/payments/pull/42",
		"pr_head_sha":         "9d0e1f2a3b4c5d6e7f8091a2b3c4d5e6f7a8b9c0",
		"pr_title":            "Fix charge rollback",
		"reason":              "Incident INC-123: rolling back a bad deploy",
		"installation_found":  true,
		"installation_id":     float64(9001),
		"permission_evidence": map[string]any{"write_found": true, "level": "write"},
		"prior_approval":      "none",
		"outcome":             "ERROR",
		"code":                "ERROR",
		"error_detail": map[string]any{
			"github_status":     float64(429),
			"github_request_id": "ABCDEF-...",
			"retry_after":       float64(45),
			"detail":            "api_error",
		},
		"received_at":         "2026-12-10T12:00:00Z",
		"decided_at":          "2026-12-10T12:00:06.1Z",
		"github_completed_at": "2026-12-10T12:00:06.1Z",
	})
}

// A zero event renders no A-19 fields at all — never null or 0 (A-39).
func TestEmitOmitsZeroFields(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	ev := Event{
		RequestID:      "3f2a9c1b8e4d0a5f6c7b8e9d0a1b2c3d",
		RequesterLogin: "alice",
		RequesterID:    1001,
		Outcome:        "DENIED",
		Code:           policy.CodeInvalidRequest,
		ReceivedAt:     now,
		DecidedAt:      now,
		// A zero time inside a non-nil pointer is omitted (A-39).
		GitHubCompletedAt: timePtr(time.Time{}),
	}
	assertEvent(t, emitToJSON(t, ev), map[string]any{
		"level":           "INFO",
		"msg":             "break_glass",
		"request_id":      "3f2a9c1b8e4d0a5f6c7b8e9d0a1b2c3d",
		"requester_login": "alice",
		"requester_id":    float64(1001),
		"outcome":         "DENIED",
		"code":            "INVALID_REQUEST",
		"received_at":     "2026-12-10T12:00:00Z",
		"decided_at":      "2026-12-10T12:00:00Z",
	})
}

// An all-zero Event emits only the handler wrapper keys.
func TestEmitZeroEventEmitsNoFields(t *testing.T) {
	assertEvent(t, emitToJSON(t, Event{}), map[string]any{
		"level": "INFO",
		"msg":   "break_glass",
	})
}

// installation_found=false is a meaningful value and must be present; the
// nil installation_id is omitted.
func TestEmitKeepsFalseBool(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 2, 0, time.UTC)
	ev := Event{
		RequestID:          "aa11bb22cc33dd44ee55ff6677889900",
		RequesterLogin:     "bob",
		RequesterID:        1002,
		Repo:               "acme/payments",
		InstallationFound:  boolPtr(false),
		Outcome:            "DENIED",
		Code:               policy.CodeNotInstalled,
		ReceivedAt:         now,
		DecidedAt:          now,
		PermissionEvidence: &PermissionEvidence{WriteFound: false},
	}
	assertEvent(t, emitToJSON(t, ev), map[string]any{
		"level":               "INFO",
		"msg":                 "break_glass",
		"request_id":          "aa11bb22cc33dd44ee55ff6677889900",
		"requester_login":     "bob",
		"requester_id":        float64(1002),
		"repo":                "acme/payments",
		"installation_found":  false,
		"permission_evidence": map[string]any{"write_found": false},
		"outcome":             "DENIED",
		"code":                "NOT_INSTALLED",
		"received_at":         "2026-12-10T12:00:02Z",
		"decided_at":          "2026-12-10T12:00:02Z",
	})
}

// A-18: a deadline timeout carries only detail; the GitHub fields are
// omitted.
func TestEmitErrorDetailPartial(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 3, 0, time.UTC)
	ev := Event{
		RequestID:      "3f2a9c1b8e4d0a5f6c7b8e9d0a1b2c3d",
		RequesterLogin: "alice",
		RequesterID:    1001,
		Outcome:        "ERROR",
		Code:           policy.CodeError,
		ErrorDetail:    &ErrorDetail{Detail: "timeout"},
		ReceivedAt:     now,
		DecidedAt:      now,
	}
	assertEvent(t, emitToJSON(t, ev), map[string]any{
		"level":           "INFO",
		"msg":             "break_glass",
		"request_id":      "3f2a9c1b8e4d0a5f6c7b8e9d0a1b2c3d",
		"requester_login": "alice",
		"requester_id":    float64(1001),
		"outcome":         "ERROR",
		"code":            "ERROR",
		"error_detail":    map[string]any{"detail": "timeout"},
		"received_at":     "2026-12-10T12:00:03Z",
		"decided_at":      "2026-12-10T12:00:03Z",
	})
}

// A-19 pins RFC 3339 UTC: times render in UTC regardless of the value's
// location.
func TestEmitRendersUTC(t *testing.T) {
	zone := time.FixedZone("west", -7*3600)            // same instant, non-UTC location
	now := time.Date(2026, 12, 10, 5, 0, 1, 2e8, zone) // = 12:00:01.2 UTC
	ev := Event{
		RequestID:  "3f2a9c1b8e4d0a5f6c7b8e9d0a1b2c3d",
		ReceivedAt: now,
		DecidedAt:  now,
	}
	assertEvent(t, emitToJSON(t, ev), map[string]any{
		"level":       "INFO",
		"msg":         "break_glass",
		"request_id":  "3f2a9c1b8e4d0a5f6c7b8e9d0a1b2c3d",
		"received_at": "2026-12-10T12:00:01.2Z",
		"decided_at":  "2026-12-10T12:00:01.2Z",
	})
}

// REQ-19: each Emit call writes exactly one line; two requests, two lines.
func TestEmitOneLinePerEvent(t *testing.T) {
	var buf bytes.Buffer
	e := NewEmitter(slog.New(slog.NewJSONHandler(&buf, nil)))
	e.Emit(Event{RequestID: "3f2a9c1b8e4d0a5f6c7b8e9d0a1b2c3d", Outcome: "APPROVED", Code: policy.CodeApproved})
	e.Emit(Event{RequestID: "aa11bb22cc33dd44ee55ff6677889900", Outcome: "DENIED", Code: policy.CodeNoWriteAccess})
	if got := strings.Count(buf.String(), "\n"); got != 2 {
		t.Fatalf("two Emits wrote %d line(s), want 2: %q", got, buf.String())
	}
}
