# Verification Strategy, Quality Gates & Coding Standards — autopen MVP v0.1

- **Kanban:** t_7de1cc12 (planning pass for parent t_73ba974f). **PLANNING ONLY** — no application code, no tests, no scaffolding written in this pass.
- **Date:** 2026-12-10
- **Inputs:** `docs/notes/mvp-scope-audit.md` (55 REQ, 25 OOS, A-1..A-36, at `feat/mvp` 00844c8), `docs/notes/architecture-and-contracts.md` (components C0..C13, A-37..A-52, at `feat/mvp` 1918d60), `docs/PRD.md` (Draft v2, f4ab809, read in full), `AGENTS.md`, `README.md` (stub), `LICENSE`, repo tree + host toolchain dry-check (this pass).
- **How to use:** the four sections (`Verification Strategy`, `Gate Criteria (QA / Review / Security)`, `MVP Test Matrix`, `Coding Standards`) are the ready-to-paste verification content of `docs/PLAN.md`. The **Coding Standards** block and the relevant **Gate Criteria** row(s) should be pasted into **every** implementation task card's acceptance criteria. Component IDs (C0..C13), requirement IDs (REQ-n), out-of-scope IDs (OOS-n) and assumptions (A-n) are stable and cross-reference the audit + architecture docs. `A-n` for n ≤ 36 adopt the audit's defaults unchanged; A-37..A-52 are the architecture doc's pins.
- **Scope guard:** OOS-1..OOS-25 remain out of scope; nothing in this doc requires any of them.

---

## Verification Strategy

### 1. Command set (exact)

The repo is **pre-scaffold**: no `go.mod`, no source, no tests, no CI (audit §4). The commands below are the exact set for this repo. Every one is either **runnable today** or **explicitly flagged with the setup task that makes it runnable**. `gofmt` is the only command runnable today, and it passes trivially (no `.go` files yet). The AGENTS.md commands (`go build ./...`, `go test ./...`, `golangci-lint run`) **cannot run yet** and are gated on the scaffold (C0).

| # | Purpose | Exact command | Runnable today? | Setup task that makes it runnable | Notes |
|---|---|---|---|---|---|
| 1 | Install dependencies | `go mod download` | **NO** | **C0** (creates `go.mod`/`go.sum`) | After C0. `go mod tidy` is a dev convenience, **not** a gate. |
| 2 | Build | `go build ./...` | **NO** | **C0** | Fails today: `pattern ./...: directory prefix . does not contain main module`. Green once C0 lands. |
| 3 | Format check | `gofmt -l .` | **YES** (exit 0, no `.go` files yet) | — (tool present) | Must print **nothing** (no unformatted files). Part of the lint gate. |
| 4 | Static vet | `go vet ./...` | **NO** (needs module) | **C0** | Toolchain subcommand (present); requires a main module. Runs in CI (C12). |
| 5 | Lint | `golangci-lint run` | **NO** (tool absent + no config) | **C0** (`.golangci.yml`) + **C12** (pins binary version in the workflow) + local `golangci-lint` install | The AGENTS.md lint gate. Tool **not installed** on the planning host; no config file exists. |
| 6 | Unit tests | `go test ./...` | **NO** | **C0** | Runs every package's `_test.go` (unit). Fails today (no module). |
| 7 | Unit + integration (race) | `go test -race ./...` | **NO** | **C0** | The **CI gate** (C12). `-race` catches data races in `internal/ratelimit` (C7) and the C4 caches. |
| 8 | Integration tests (full stack) | `go test -race ./internal/web/` | **NO** | **C0** + **C13** (`web_test.go`, `fakes_test.go`) | httptest full flow login → submit against a TLS fake GitHub (A-51). Green once C13 lands. |
| 9 | End-to-end smoke (gated) | `go test -race ./e2e/` | **NO** | **C0** + **C13** (`e2e/e2e_test.go`) + **C12** (CI secrets) + a disposable GitHub org | **Gated** (A-31): runs only when the throwaway-account user-token CI secret is present; otherwise a clean skip. Real login, assert the review appears + a non-writer is denied. |
| 10 | Image build (local) | `docker build -t autopen:dev .` | **NO** | **C0** (Dockerfile is **C10**) | Validates the multi-stage `golang:1.27` → distroless-nonroot build (A-29). **No registry push** (OOS-22). |
| 11 | Manifest check (no cluster) | `kubectl apply --dry-run=client -f deploy/k8s/` | **NO** | **C10** | Client-side dry-run; validates the 7 manifests are valid YAML after placeholder substitution (A-47). No cluster required. |
| 12 | CI (all of the above) | Forgejo Actions — `.forgejo/workflows/ci.yml` | **NO** | **C12** | Runs 2, 4, 7, 5 in order; the E2E job (9) runs only when its secrets are present (REQ-54). **Runner availability is unverified (A-30) — C12 must verify before CI is treated as a gate.** |

> **Single source of truth for the gate commands.** Cards and the QA gate reference commands by their number above (e.g. "command 7 green") so the command text is defined exactly once.

### 1a. Current repository state (dry check, 2026-12-10)

Recorded by running the checks on the planning host; this is what "not runnable yet" means concretely.

**Host toolchain**

| Tool | State | Path / version |
|---|---|---|
| `go` | present | `/opt/homebrew/bin/go` — `go1.27.4 darwin/arm64` |
| `gofmt` | present | `/opt/homebrew/bin/gofmt` |
| `go vet` | present (toolchain subcommand) | needs a main module to do anything useful |
| `golangci-lint` | **ABSENT** | not installed; no config file exists |
| `docker` | present | `/opt/homebrew/bin/docker` |
| `kubectl` | present | `/opt/homebrew/bin/kubectl` |

**Files / config (all ABSENT until the named task creates them)**

| Path | Present? | Created by |
|---|---|---|
| `go.mod` / `go.sum` | **ABSENT** | C0 |
| `.gitignore` | **ABSENT** | C0 |
| `.golangci.yml` | **ABSENT** | C0 |
| `Makefile` | **ABSENT** (optional, A-48) | C0 |
| any `*.go` source | **0 files** | C2–C9 |
| `Dockerfile` | **ABSENT** | C10 |
| `deploy/k8s/` | **ABSENT** | C10 |
| `test/fixtures/` | **ABSENT** | C1 |
| `e2e/` | **ABSENT** | C13 |
| `.forgejo/` / `.github/` (CI) | **ABSENT** (no workflow files) | C12 |
| `docs/runbook.md` | **ABSENT** | C11 |

**Current behavior of the AGENTS.md commands** (observed, 2026-12-10):

- `go build ./...` → exit **1**: `pattern ./...: directory prefix . does not contain main module or its selected dependencies`.
- `go test ./...` → **FAIL [setup failed]** (no main module).
- `go vet ./...` → refuses (no main module).
- `gofmt -l .` → exit **0**, no output (no `.go` files).
- `golangci-lint run` → **cannot run** (binary not installed).

**Consequence:** no gate in this document is executable until **C0 (scaffold)** lands. C0 is therefore the first phase and a hard prerequisite for every other phase (see §2).

### 2. Per-phase verification (phase gates)

Implementation is dependency-ordered into eight phases. A phase's **gate** is the binary set of conditions that must all hold before the next phase may start. Gates reference the command numbers in §1 and the components in the architecture doc. "Green" means exit code 0 with the stated assertion.

Phase dependency graph:

```
P0 scaffold+CI ─┬─► P1 spike ───────────────► P3 githubapp ─┐
                └─► P2 foundation (cfg/sess/policy/audit/rl) ┤
                                                              ├─► P4 web/orchestrator ─► P5 binary+deploy ─► P7 tests+CI ─► END-OF-BOARD GATES
                P6 docs (README/runbook) ──────────────────────────────────────────────┘
```

**P0 — Scaffold + CI skeleton (C0, C12).** *Unblocks P1 and P2 (all parallel branches).*
- [ ] Command 2 `go build ./...` exits 0.
- [ ] Command 4 `go vet ./...` exits 0.
- [ ] Command 7 `go test -race ./...` exits 0 (an empty suite passes; the point is the command *runs*).
- [ ] Command 3 `gofmt -l .` prints nothing.
- [ ] Command 5 `golangci-lint run` exits 0 (`.golangci.yml` present).
- [ ] `go.mod` declares module `forgejo.tailf3731.ts.net/gigawhat/autopen`, `go 1.27`, and pins `google/go-github`, `shurcooL/githubv4`, `golang.org/x/time`, `prometheus/client_golang` (A-36). The pinned `x/time` release **exposes `rate.Limiter.Tokens()`** for the non-consuming check, or the scaffold card records the delta (A-38 constraint) — no silent library swap.
- [ ] `.forgejo/workflows/ci.yml` exists and a CI run on push is **green**; **runner availability verified** (A-30).
- **FAIL if** any of the above is not met. P0 is a hard prerequisite — no later phase starts on a red P0.

**P1 — GitHub API spike (C1).** *Depends P0. Unblocks P3.* (Critical path — the PRD-mandated spike, REQ-55.)
- [ ] `docs/notes/spike-github-api.md` exists and records a **pass/fail + evidence** for each of the six verifications: A-1 (OAuth web-flow endpoints), **A-2 (App `APPROVE` satisfies required-review protection/rulesets)** , A-3 (GraphQL `installation` field shape), A-4 (collaborator-role query shape), A-5 (App review author identity), A-6 (App permission matrix).
- [ ] `test/fixtures/*.json` exist — captured real GitHub responses, at minimum: installation lookup (found **and** not-found), collaborator/permission result, App-authored review list, approve response, PR fetch.
- [ ] The **A-2 premise result is recorded**; if App approval does **not** satisfy required reviews, the spike **escalates to the PRD owner before C4's approval work starts** (audit §5) — everything else proceeds.
- [ ] **No production code added** — spike code lives in a throwaway module outside the repo (A-50); only the note + fixtures land.
- **FAIL if** any of A-1..A-6 is unrecorded, or A-2 fails without an owner escalation.

**P2 — Foundation: `config`/`session`/`policy`/`audit`/`ratelimit` (C2, C3, C5, C6, C7).** *Depends P0. Unblocks P4, P5, P7.* (Runs in parallel; off the critical path.)
- [ ] Command 7 restricted to these packages exits 0: `go test -race ./internal/config/ ./internal/session/ ./internal/policy/ ./internal/audit/ ./internal/ratelimit/`.
- [ ] **Policy table tests are exhaustive** (REQ-52): permission matrix (all 6 levels × `AllowsWrite` per A-7) × PR state (open / closed / draft-allowed / draft-blocked) × author mode (`REQUIRE_AUTHOR` on/off) × staleness (`none`/`current`/`stale`) × cooldowns (in-window / exceeded user / exceeded repo).
- [ ] **`ParsePRURL` table tests** cover the valid canonical form **and** every invalid class (non-https, host ≠ webHost, malformed path, bad number, userinfo/port) (REQ-52, A-16/A-43).
- [ ] **Config validation table** covers all 13 vars — a valid row **and** every invalid cell of the C2 table (missing required, bad PEM, non-32-byte `SESSION_KEY`, bad bool/affiliation, `<1` rate, bad `ADDR`/`LOG_LEVEL`) (REQ-52, REQ-43).
- [ ] **Session unit:** AES-256-GCM round-trip, tamper detection (bad key / flipped byte), expiry, cookie flags (A-42), CSRF generate + constant-time check, OAuth `state` validate (REQ-36/37, A-21).
- [ ] **Ratelimit unit:** token-bucket check vs consume, correct `retryAfter`, idle eviction (REQ-30, A-13/A-15/A-38).
- [ ] **Audit unit:** `Emit` produces exactly the A-19 attribute names, omits nil/zero (never `null`/`0`), one event per request (REQ-14/19, A-39).
- [ ] `internal/policy` **imports stdlib only** (no I/O) — enforced by lint + review (REQ-24, AGENTS.md invariant).
- [ ] Commands 3 and 5 clean for the changed packages.
- **FAIL if** any unit package is red, any REQ-52 table is not exhaustive, or policy imports non-stdlib.

**P3 — GitHub integration: `internal/githubapp` (C4).** *Depends P1 + P2. Unblocks P4.* (Critical path.)
- [ ] Command 7 restricted exits 0: `go test -race ./internal/githubapp/` (unit against a base-URL / test PEM, A-51).
- [ ] Every C4 exported signature exists **verbatim** per the architecture Interfaces table (`New`, `AppJWT`, `AppSlug`, `ExchangeCode`, `VerifyUser`, `InstallationToken`, `InstallationID`, `FetchPR`, `CheckWriteAccess`, `ListAppReviews`, `Approve`, `BuildReviewBody`, `ReviewMarkerLine`, `APIError`, `ErrTokenInvalid`, `ErrLookupTruncated`).
- [ ] `InstallationID` returns `found=false, err=nil` for **both** null and repo-not-visible (no repo-existence leakage, REQ-26/A-3).
- [ ] `CheckWriteAccess` loops `hasNextPage` at 100/page with the **10-page cap** → `ErrLookupTruncated` (A-12/A-28).
- [ ] `VerifyUser` uses the 60 s cache **keyed by `SHA-256(token)`** (never the raw token, A-25/REQ-7); 401 → `ErrTokenInvalid` (REQ-38).
- [ ] `Approve` sends `commit_id` = the step-4 `head.sha` (A-17); `BuildReviewBody` output matches the **exact A-14 template** including the `🚨 break-glass approval via autopen` marker line (asserted verbatim, A-52).
- [ ] `internal/githubapp` does **not** import `internal/policy` (dependency rule, architecture).
- [ ] Commands 3 and 5 clean.
- **FAIL if** any signature deviates, the marker/body is not verbatim, or a dependency-rule import appears.

**P4 — Web / orchestrator: `internal/web` (C8).** *Depends P2 + P3. Unblocks P5, P7.* (Critical path.)
- [ ] Command 2 exits 0 and command 7 restricted exits 0: `go test -race ./internal/web/` (unit: `parse_test.go` REQ-52 tables, `home_test.go`, `oauth_test.go`).
- [ ] Route table matches the HTTP table **exactly** (GET `/`, GET `/login/callback`, POST `/requests`, POST `/logout`, GET `/healthz`, GET `/readyz`, GET `/metrics`, GET `/static/style.css`).
- [ ] Middleware order is the pinned chain: request-id → security headers → metrics (architecture).
- [ ] `POST /requests` follows the **10-step lifecycle table** (REQ-32) with the 25 s per-request deadline (A-18) and emits **exactly one audit event** on every terminal path **except** the three no-audit cases (no-session 302, CSRF 403, `/login/callback` pages) (A-11/REQ-19).
- [ ] HTTP **status mapping matches A-40**: no-session 302 · CSRF 403 · `INVALID_REQUEST` 400 (form re-render) · `RATE_LIMITED` 429 + `Retry-After` · all other denials + `ERROR` → 200 · success 200.
- [ ] **Security headers present on every response** (CSP / `nosniff` / `no-referrer`, A-33); **no inline script or style** in any template.
- [ ] `/healthz` → 200 `ok` · `/readyz` → 200 `ready` iff config valid + key parsed + not shutting down, **no GitHub calls** (A-23/OOS-24) · `/metrics` returns the three pinned metrics (A-46).
- [ ] Commands 3 and 5 clean.
- **FAIL if** route/status/header contracts deviate or the audit-one-per-path invariant is broken.

**P5 — Binary + deployment: `cmd/autopen` (C9) + `Dockerfile` + k8s (C10).** *Depends P4. Unblocks P7-E2E, the QA gate, P6.*
- [ ] `go build -o /tmp/autopen ./cmd/autopen` exits 0.
- [ ] With **valid** config the binary serves: `/healthz` → 200 `ok`; `/readyz` → 200 `ready`; `/metrics` → Prometheus text with the 3 metrics; unauthenticated `/` → 302 to `{web}/login/oauth/authorize`.
- [ ] With **invalid** config the binary **fails fast** (non-zero exit, clear message): missing required var / bad `SESSION_KEY` / unparseable PEM (REQ-41/43).
- [ ] **Graceful shutdown**: on `SIGTERM` in-flight requests drain within the 25 s timeout and the process exits cleanly (REQ-46/A-27).
- [ ] Command 10 `docker build -t autopen:dev .` succeeds (multi-stage, distroless-nonroot, `CGO_ENABLED=0`, port 8080) (A-29). **No registry push** (OOS-22).
- [ ] Command 11 `kubectl apply --dry-run=client -f deploy/k8s/` succeeds — 7 manifests, valid YAML, `__UPPER_SNAKE_PLACEHOLDER__` convention (A-47/A-27/A-28).
- [ ] Commands 3 and 5 clean.
- **FAIL if** the binary won't start cleanly, probes/metrics are wrong, the image won't build, or any manifest is invalid.

**P6 — Documentation: `README.md` + `docs/runbook.md` (C11).** *Depends P2 (runbook content needs the pinned contracts). Unblocks the QA gate.*
- [ ] `README.md` is a **real** doc (not the stub): what/why, quickstart (install the App → submit a request → where the logs go), link to the runbook, and a note on the `prometheus/client_golang` dependency (REQ-50).
- [ ] `docs/runbook.md` exists and covers **all** of: GitHub App creation (permission matrix A-6, callback-URL registration, client-secret handling), installation, k8s deployment **including the placeholder table**, the code-owner caveat (REQ-8 static text A-22), log-pipeline **retention ≥ 13 months + immutability + HA** (REQ-16/49, R7), GHES via `GITHUB_API_BASE` (A-16), and the drain/PDB note (A-28).
- [ ] **No frozen file changed**: `LICENSE`, `AGENTS.md`, `docs/PRD.md`, `docs/notes/mvp-scope-audit.md` (architecture File-Ownership "frozen" list).
- **FAIL if** any required runbook topic is missing or a frozen file was touched.

**P7 — Test suite: integration + E2E + CI wiring (C12, C13).** *Depends P4/P5 + C1 fixtures. Unblocks the end-of-board gates.* (Critical path terminus.)
- [ ] Command 8 `go test -race ./internal/web/` exits 0 — C13's full-stack integration asserts the **exact approval call** and the **exact audit JSON for every one of the 10 outcome codes** (REQ-53).
- [ ] The **no-secrets-in-logs** assertion passes across all 10 codes **plus** the login / cancel / revoked flows (A-32).
- [ ] The **security regression set** passes: CSRF token, cookie flags, OAuth `state` (REQ-53).
- [ ] Command 9 `go test -race ./e2e/` is **green when secrets are present** (a real review appears; a non-writer is denied) and a **clean skip otherwise** (gated, A-31/REQ-54).
- [ ] The CI workflow runs commands 2, 4, 7, 5 **green**, with the E2E job (9) gated on secrets presence (REQ-54).
- [ ] Commands 3 and 5 clean across the tree.
- **FAIL if** any outcome code lacks an exact-value assertion, the no-secrets assertion fails, or a required security regression is missing.

---

## Gate Criteria (QA / Review / Security)

Three independent end-of-board gates. **Each item is binary (pass/fail)**; a gate passes only if **every** item passes. The gate is run after P7; all three must pass before the board is closed. Evidence is the artifact a reviewer records.

### Gate A — End-to-end QA

| # | Criterion (binary) | Required evidence |
|---|---|---|
| A1 | Command 2 `go build ./...` exits 0 | CI run log / local exit code |
| A2 | Command 4 `go vet ./...` exits 0 | CI run log |
| A3 | Command 7 `go test -race ./...` exits 0 (all unit + integration) | CI run log, test count > 0 |
| A4 | Command 5 `golangci-lint run` exits 0; command 3 `gofmt -l .` prints nothing | CI run log |
| A5 | Integration suite asserts the **exact approval call + exact audit JSON for every one of the 10 outcome codes** (`NOT_INSTALLED`, `NO_WRITE_ACCESS`, `PR_NOT_OPEN`, `NOT_AUTHOR`, `ALREADY_APPROVED`, `COOLDOWN`, `RATE_LIMITED`, `INVALID_REQUEST`, `ERROR`, `APPROVED`) | `internal/web/web_test.go` + passing run |
| A6 | **E2E green when secrets present**: a real GitHub PR receives the App review; a non-writer is denied; login works | gated E2E run log (or an explicit, justified skip if secrets absent) |
| A7 | **No secrets in any emitted log line** across all 10 codes + login/cancel/revoked flows (A-32) | no-secrets assertion in `web_test.go`, passing |
| A8 | Security headers (CSP / `nosniff` / `no-referrer`) present on responses; cookie flags `HttpOnly`+`Secure`+`SameSite=Lax` correct (REQ-42/36) | header/cookie assertions in integration |
| A9 | `/healthz` → 200; `/readyz` → 200 (config valid, no GitHub calls); `/metrics` returns the 3 pinned metrics (REQ-44/45, A-23/A-46) | probe + metrics assertions |
| A10 | **KPI 1**: 100 % of requests reach a definitive outcome (approved or denied-with-code) within 30 s | duration-histogram / timing assertion spanning the 30 s KPI |
| A11 | **KPI 3 / REQ-28**: **zero** approvals granted to non-writers | policy table + integration both assert it |
| **Verdict** | **PASS iff A1–A11 all pass.** Any single fail → the board is **not** shippable; file the failing item as a rework card. | |

### Gate B — Code review

| # | Criterion (binary) | Required evidence |
|---|---|---|
| B1 | Every commit is a **Conventional Commit** `<type>: <imperative summary>`, type ∈ `feat, fix, docs, refactor, test, chore, ci`, summary ≤ 72 chars | `git log` for the branch |
| B2 | **License header** on every new/changed `.go` file: `// Copyright 2026 The autopen Authors` + `// SPDX-License-Identifier: Apache-2.0` (A-34) | the diff |
| B3 | `internal/policy` imports **stdlib only** (pure, no I/O) — AGENTS.md invariant | the diff / import graph |
| B4 | **Single-writer file ownership respected** — no card modified a file owned by another component (architecture File Ownership Map; hotspots `internal/config` + `internal/policy/types.go`) | the diff, cross-checked to the map |
| B5 | **Dependency rule** held: `policy`/`session`/`config` stdlib-only; `githubapp` imports `config` + the two GitHub libs; `audit` imports `policy`; `ratelimit` imports `x/time/rate` only; `web` is the sole broad fan-out; **no import cycles** | import graph |
| B6 | **Scope guard**: no OOS-1..OOS-25 item implemented (no DB, no alerting, no `/history`, no merge, no webhook, no Helm, etc.) | the diff vs the Scope Guard table |
| B7 | Commands 2, 4, 5, 7 all green for the branch (no failing tests / lint / broken build) | CI run log |
| B8 | **Comments only where strictly necessary** (see Coding Standards) — no narration of what the code does | the diff |
| B9 | Diff is minimal and focused (no unrelated reformat/refactor smuggled in) | the diff |
| **Verdict** | **PASS iff B1–B9 all pass.** | |

### Gate C — Security review

| # | Criterion (binary) | Required evidence |
|---|---|---|
| C1 | **No secrets in any log line** (REQ-17): assert absence of the App PEM key, `SESSION_KEY` (raw **and** base64), `GITHUB_CLIENT_SECRET`, user tokens, installation tokens, and cookie values — across all outcome codes + login/cancel/revoked (A-32) | no-secrets assertion, passing |
| C2 | Session cookie is **AES-256-GCM** encrypted, `HttpOnly`, `Secure`, `SameSite=Lax`, 8 h TTL (REQ-36) | session unit + integration assertions |
| C3 | **CSRF**: per-session token bound to forms, checked with `subtle.ConstantTimeCompare`; a mismatch → 403, **no audit** (REQ-37, A-11) | integration security regression |
| C4 | **OAuth `state`** generated, sent, and validated on callback; mismatch/absent → 400, no session (REQ-37, A-21) | integration |
| C5 | Secrets **never in URLs** (REQ-41): client secret / keys not in any `Location`/`Set-Cookie`/redirect | integration assertion |
| C6 | **Least privilege**: App = **PR Read&Write + Metadata Read** (+ Contents Read only if the spike requires it, A-6); user OAuth scope = **`read:user` only** (REQ-40); user token used for `GET /user` **only** | runbook App matrix + `oauth.go` |
| C7 | **Identity re-verified on every request** via `GET /user`; the cookie is never trusted alone (REQ-7) | integration (a forged/rotated cookie is rejected) |
| C8 | **Security headers** on every response: CSP (A-33 value), `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`; **no inline script or style** (REQ-42) | header assertions |
| C9 | **No existence leakage**: public-not-installed and private-not-installed yield the **same** `NOT_INSTALLED` message (REQ-26); a non-existent PR number yields the same `PR_NOT_OPEN` message (A-49) | integration |
| C10 | **No other-collaborator leakage**: `NO_WRITE_ACCESS` + audit evidence reference **only the requester's own** account/level (REQ-10/15) | integration + audit JSON |
| C11 | Reason text is **template-escaped on render** (auto-escaping) and stored verbatim in the log; **no source code is ever fetched** (REQ-20) | integration (a reason with HTML/`<script>` is escaped) |
| C12 | **Ingress exposes only `/`** with TLS; `/metrics`, `/healthz`, `/readyz` are reachable in-cluster only, **never** publicly (A-47/A-23) | `deploy/k8s/ingress.yaml` |
| **Verdict** | **PASS iff C1–C12 all pass.** A single secret-in-logs finding (C1) is an automatic, blocking FAIL. | |

---

## MVP Test Matrix

Critical user journeys from the PRD mapped to test type and requirement IDs. Each journey has **at least one** test entry; coverage is minimal but sufficient to ship with confidence (unit for pure logic, integration for the full stack against a fake GitHub, e2e gated for the real loop). Test *locations* are the owning component's files (architecture File Ownership Map).

| # | Critical journey (PRD) | Unit (owner) | Integration (C13) | E2E (C13, gated) | REQ IDs |
|---|---|---|---|---|---|
| J1 | **Sign in** via GitHub App OAuth (success path) | C3: AES-256-GCM round-trip, CSRF gen/check, `state` validate | C13: login → `/login/callback` → session cookie set (8 h, flags) | C13: real login with throwaway account | REQ-2, REQ-36, REQ-37 |
| J2 | Sign-in edge: **user cancels consent** | — | C13: `?error=access_denied` → friendly page, **no** session | — | REQ-38 |
| J3 | Sign-in edge: **token later revoked/invalid** | C4: `VerifyUser` 401 → `ErrTokenInvalid` | C13: 401 on `GET /user` → cookie cleared, 302 to login w/ notice | — | REQ-7, REQ-38 |
| J4 | **Submit PR URL + reason → PR approved** (core break-glass, S1) | C5: `Decide` → `APPROVED`; C8: `ParsePRURL` tables | C13: full flow asserts exact `POST /reviews {event:APPROVE, commit_id, body}` + exact `APPROVED` audit JSON | C13: a real PR receives the App review | REQ-3, REQ-5, REQ-6, REQ-31, REQ-32 |
| J5 | Denial: **`NOT_INSTALLED`** (public **and** private, no leakage, S4) | C5: installation not-found | C13: public-not-installed **and** private-not-installed → identical message, 200 + audit | — | REQ-9, REQ-12, REQ-26 |
| J6 | Denial: **`NO_WRITE_ACCESS`** (collaborator-only; requester evidence only) | C5: permission matrix (write/maintain/admin pass; read/triage/none deny, A-7) | C13: requester absent → `write access not found for @login (found: read)`; audit `permission_evidence` requester-only | C13: a **non-writer is denied** | REQ-9, REQ-10, REQ-13, REQ-15, REQ-28 |
| J7 | Denial: **`PR_NOT_OPEN`** (closed / draft-blocked / non-existent, no leakage) | C5: PR state (open vs closed vs draft×`ALLOW_DRAFTS`) | C13: closed PR, draft w/ `ALLOW_DRAFTS=false`, and 404 number → same `PR #{n} is not open.` | — | REQ-9, REQ-27, A-49 |
| J8 | Denial: **`NOT_AUTHOR`** (only when `REQUIRE_AUTHOR=true`) | C5: author-match under both modes | C13: `REQUIRE_AUTHOR=true` + non-author → `NOT_AUTHOR`; `=false` → proceeds | — | REQ-4, REQ-9 |
| J9 | **Idempotency / staleness**: `ALREADY_APPROVED` (current) vs re-approval (stale) | C5: `ClassifyPrior` (none/current/stale; Bot+`slug[bot]` **or** marker fallback, A-5) | C13: App review on current head → `ALREADY_APPROVED` (friendly); on older head → re-approve + stale hint | — | REQ-11, REQ-29, A-5, A-10 |
| J10 | **Throttling**: `COOLDOWN` (user/repo windows) + `RATE_LIMITED` (HTTP) | C7: token-bucket check vs consume, `retryAfter`, eviction | C13: user window exhausted → `COOLDOWN` + retry-after; HTTP limiter → 429 `RATE_LIMITED` | — | REQ-9, REQ-30, REQ-39, A-13, A-15 |
| J11 | **Audit trail**: one complete JSON event per request, **no secrets** (S3) | C6: `Emit` exact A-19 fields, omit-if-nil | C13: exact JSON asserted for **every** code; no-secrets-in-logs across all codes + login/cancel/revoked | — | REQ-14, REQ-15, REQ-17, REQ-18, REQ-19, REQ-20, A-32 |
| J12 | **GitHub failure** → `ERROR` with code (honor `Retry-After`) | C4: `APIError` surfacing (status / `X-GitHub-Request-Id` / `Retry-After`) | C13: fake 429+retry-after, 5xx, and context-deadline → `ERROR` + `error_detail`; clean user message | — | REQ-33, A-17, A-18 |
| J13 | **Security regression**: CSRF / cookie flags / OAuth `state` | C3: CSRF constant-time, cookie flags | C13: CSRF mismatch → 403 no audit; `state` mismatch → 400; flags asserted | — | REQ-36, REQ-37, A-21, A-32 |
| J14 | **Ops**: `/healthz`, `/readyz` (no GitHub calls), `/metrics` | — | C13: probes 200; `/metrics` returns the 3 pinned metrics; KPI-1 duration histogram spans 30 s | C13: smoke against the built binary | REQ-44, REQ-45, A-23, A-46 |

**Coverage note.** J4 + J6 + J9 + J11 together prove the KPI-1/KPI-3/KPI-4 service-side signals (definitive outcome, zero non-writer approvals, complete events). J5 + J7 prove the no-leakage invariants. J10 + J12 prove the failure and abuse-control paths. The three gated e2e cells (J1, J4, J6) are the only ones requiring real GitHub credentials; everything else runs in CI against the fake.

---

## Coding Standards

The block below is **copy-paste ready** for every coding task card's acceptance criteria. Paste the whole "Every coding task must satisfy" list; the two **Mandatory** items are non-negotiable.

> **Every coding task must satisfy:**
>
> 1. **Comments only when strictly necessary** — a non-obvious invariant, an edge case, or *why* a workaround exists. **Never narrate what the code does.** Keep comments short and concise. *(Mandatory.)*
> 2. **No task may be marked complete with failing tests, lint errors, or a broken build.** Before completing a card, commands 2 (`go build ./...`), 4 (`go vet ./...`), 5 (`golangci-lint run`), 7 (`go test -race ./...`) and 3 (`gofmt -l .` must print nothing) must all be green for the packages you touched. *(Mandatory.)*
> 3. **License header** on every new or changed `.go` file: `// Copyright 2026 The autopen Authors` followed by `// SPDX-License-Identifier: Apache-2.0` (A-34).
> 4. **Conventional Commits**: `<type>: <imperative summary>` with type ∈ `feat, fix, docs, refactor, test, chore, ci`; summary ≤ 72 characters; body only for non-obvious changes (AGENTS.md).
> 5. **`internal/policy` stays a pure function** — stdlib-only imports, no I/O. It is the table-tested core (REQ-24, AGENTS.md invariant).
> 6. **Single-writer ownership**: modify only the files your card owns (architecture File Ownership Map). To add an env var, change `internal/config`'s contract in the plan first; to add a `Code`, change `internal/policy/types.go` — never patch another component's file.
> 7. **Dependency rule**: respect the pinned import fan-out (architecture). No import cycles; no package imports another's test files; no test file defines production behavior.
> 8. **No scope creep**: do not implement any OOS-1..OOS-25 item; a new dependency beyond the architecture Key-Dependencies table is a docs change first.
>
> **Verify with** (from the repo root, once the Go module exists): `go build ./... && go vet ./... && golangci-lint run && go test -race ./...` — all must exit 0, and `gofmt -l .` must print nothing.

---

## SOURCES

- `docs/notes/mvp-scope-audit.md` (`feat/mvp` 00844c8): the 55 REQ, 25 OOS, A-1..A-36, the pre-scaffold repo inventory, host-toolchain state, critical-path and hotspot analysis. The §1a dry-check re-confirms its §4 tool/file findings as of this pass.
- `docs/notes/architecture-and-contracts.md` (`feat/mvp` 1918d60): components C0..C13, the request-lifecycle table, package contracts, audit `Event` schema, the `Code` enum (10 codes), metrics, file-ownership map, scope guard, and A-37..A-52. The §2 phase gates and the component/file/contract references in every section derive from it.
- `docs/PRD.md` (f4ab809, Draft v2, read in full): user stories S1–S4, the request lifecycle, the Test Strategy (unit / integration / e2e / security regression), Security & Privacy, Deployment, Configuration, KPIs, and Risks R1–R10 — the source of every journey in the MVP Test Matrix and every security criterion in Gate C.
- `AGENTS.md` (f4ab809): the module path, package layout, the AGENTS.md build/test/lint commands, the pure-`policy` invariant, Conventional Commits, and the license-header rule — the basis of the command set and the Coding Standards block.
- `README.md` (f4ab809, the 2-line stub to be replaced by C11) and `LICENSE` (Apache-2.0).
- **This pass's dry-check** (2026-12-10, on the planning host): `go version`, `command -v` for each tool, existence probes for every must-exist path, `find` for `*.go` and workflow files, and observed exit codes of `go build ./...`, `go test ./...`, `go vet`, `gofmt -l .` — recorded verbatim in §1a.
