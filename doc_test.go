// Copyright 2026 The autopen Authors
// SPDX-License-Identifier: Apache-2.0

package autopen

import (
	"os"
	"strings"
	"testing"
)

// TestModuleContract pins the A-36 scaffold decision: module path, go
// directive, and the four required dependency paths with their scaffold-time
// versions. A dependency bump is a C0 change and updates this table in the
// same commit.
func TestModuleContract(t *testing.T) {
	data, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatalf("reading go.mod: %v", err)
	}
	lines := strings.Split(string(data), "\n")
	module, goDirective, requires := "", "", map[string]string{}
	inRequire := false
	for _, line := range lines {
		switch {
		case strings.HasPrefix(line, "module "):
			module = strings.TrimSpace(strings.TrimPrefix(line, "module "))
		case strings.HasPrefix(line, "go "):
			goDirective = strings.TrimSpace(strings.TrimPrefix(line, "go "))
		case line == "require (":
			inRequire = true
		case line == ")":
			inRequire = false
		case inRequire:
			fields := strings.Fields(line)
			if len(fields) == 2 {
				requires[fields[0]] = fields[1]
			}
		}
	}

	wantModule := "forgejo.tailf3731.ts.net/gigawhat/autopen"
	if module != wantModule {
		t.Errorf("module = %q, want %q", module, wantModule)
	}
	if goDirective != "1.27" {
		t.Errorf("go directive = %q, want %q", goDirective, "1.27")
	}
	for path, version := range map[string]string{
		"github.com/google/go-github/v93":     "v93.0.0",
		"github.com/prometheus/client_golang": "v1.25.0",
		"github.com/shurcooL/githubv4":        "v0.0.0-20260209031235-2402fdf4a9ed",
		"golang.org/x/time":                   "v0.16.0",
	} {
		if got := requires[path]; got != version {
			t.Errorf("require %s = %q, want %q", path, got, version)
		}
	}
}
