# AGENTS.md

Guidance for AI coding agents working in this repository.

## Stack Overview

- Go 1.27+, single stateless binary, module `forgejo.tailf3731.ts.net/gigawhat/autopen`; deployed to k8s (1 replica)
- Stdlib `net/http` (Go 1.22+ routing) with server-rendered `html/template` UI; no JS framework
- `log/slog` JSON logging is the audit system of record; no database
- GitHub via `google/go-github` (REST) + `shurcooL/githubv4` (GraphQL); in-memory rate limiting (`golang.org/x/time/rate`)
- Layout: `cmd/autopen` entrypoint + `internal/` packages: `config`, `session`, `githubapp`, `policy`, `audit`, `ratelimit`, `web`

## Build, Test, Lint

The repo is pre-scaffold (PRD only); these apply once the Go module exists:

```sh
go build ./...      # build
go test ./...       # unit + httptest integration
golangci-lint run   # lint
```

`internal/policy` must stay a pure function (no I/O) — it is the table-tested core.

## Git Commit Messages

Conventional Commits: `<type>: <imperative summary>` with types `feat`, `fix`, `docs`, `refactor`, `test`, `chore`, `ci`.
Keep the summary ≤ 72 chars; add a body only for non-obvious changes. Example: `feat: add break-glass request handler`.

## Pointers to Deeper Docs

- `PRD.md` — source of truth: scope, request lifecycle, denial codes, risks. Read before changing behavior.
- `README.md` — user-facing overview and setup (currently a stub; expand at scaffold time).
- `docs/runbook.md` (planned) — GitHub App creation/installation and k8s deployment; until it exists, see PRD §4/§5.
- `LICENSE` — Apache-2.0; keep license headers on new Go files.
