// Copyright 2026 The autopen Authors
// SPDX-License-Identifier: Apache-2.0

package web

import "embed"

// assets embeds the server-rendered UI: the templates and the single
// stylesheet served from /static/style.css (A-33: no inline script or
// style; no JavaScript at all, REQ-21).
//
//go:embed templates static
var assets embed.FS
