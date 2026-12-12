# Architecture and Contracts — autopen MVP v0.1

- **Kanban:** t_a138ea56 (planning pass for parent t_73ba974f). PLANNING ONLY — no application code, no scaffolding, no dependency installs in this pass.
- **Date:** 2026-12-10
- **Inputs:** `docs/notes/mvp-scope-audit.md` (55 REQ, 25 OOS, A-1..A-36, at `feat/mvp` 00844c8), `docs/PRD.md` (Draft v2, f4ab809, read in full), `AGENTS.md`, `README.md` (stub), `LICENSE`, repo tree.
- **How to use:** these five sections (`Architecture and Component Boundaries`, `Data Model`, `Interfaces / APIs`, `Key Dependencies`, `File Ownership Map`) are the ready-to-paste architecture content of `docs/PLAN.md`. Component IDs are C0..C13; assumptions added by this doc continue the audit's numbering as **A-37..A-52**. Text marked **pinned by this doc** is a design decision made here (not in the audit or PRD): tests must assert it verbatim, and changing it is a docs+tests change. References to `A-n` (n ≤ 36) adopt the audit's recommended defaults unchanged.
- **Pre-fan-out pins (parent's list):** all five decisions the parent flagged are resolved here — A-1 → config contract (C2) + OAuth flow (C4); A-11 → `Code` enum (C5) + 400 status (C8); A-14 → `BuildReviewBody` (C4); A-16 → host derivation (C2) + client base (C4); A-19 → audit `Event` schema (C6).
- **Scope guard:** OOS-1..OOS-25 (audit §2) remain out of scope; none of the contracts below requires any of them (see `Scope Guard`).

---

## Architecture and Component Boundaries

### System overview

`autopen` is a single stateless Go binary (REQ-1) serving a server-rendered web UI (REQ-21). A signed-in user submits a PR URL + reason; the service verifies the requester's identity live with their OAuth user token (REQ-7), runs an ordered check pipeline against the GitHub API (REQ-32), and either approves the PR with the App's installation token or renders a coded denial. Every request emits exactly one structured JSON audit event to stdout (REQ-14/19); the cluster log pipeline is the audit system of record — the service itself persists nothing (OOS-3).

```
                ┌────────────────────────── single Go binary ──────────────────────────┐
 Browser ──────►│ internal/web:  middleware (req-id → headers → metrics) → handlers     │
 (form/HTML)    │   home, /login/callback, /requests, /logout, /healthz, /readyz,       │
                │   /metrics, /static                                                   │
                └───┬──────────┬──────────┬──────────┬──────────┬──────────┬───────────┘
                    │          │          │          │          │          │
              ┌─────▼───┐ ┌────▼─────┐ ┌──▼──────┐ ┌▼──────┐ ┌──▼─────┐ ┌──▼─────┐
              │ config  │ │ session  │ │ githubapp│ │policy │ │ ratelimit│ │ audit │
              │ (env,   │ │ (AES-GCM │ │ (ALL     │ │ (PURE │ │ (token  │ │ (slog  │
              │  start- │ │  cookie, │ │  GitHub  │ │  deci-│ │  buckets│ │  JSON) │
              │  up)    │ │  CSRF)   │ │  traffic)│ │  sion)│ │  in-mem)│ │ stdout)│
              └─────────┘ └──────────┘ └──────────┘ └───────┘ └─────────┘ └────────┘
                cmd/autopen wires: config.Load → slog JSON → ratelimit.New → githubapp.New → web.New
  Runtime: Dockerfile → k8s (Deployment×1, Service, Ingress+TLS, Secret, ConfigMap, PDB) → log pipeline
```

**Dependency rule (pinned by this doc):** the only package with a broad import fan-out is `internal/web` — it is the orchestrator. `internal/policy` imports stdlib only (AGENTS.md invariant: pure, table-tested core); `internal/session` and `internal/config` import stdlib only; `internal/githubapp` imports `config` + the two GitHub libraries; `internal/audit` imports `policy` (for `Code`); `internal/ratelimit` imports only `golang.org/x/time/rate`. No import cycles. No package may import another's test files, and no test file may define production behavior.

### Request lifecycle — who executes each step

The web handler (`internal/web/requests.go`, C8) owns the ordered pipeline; policy (C5) supplies the pure decisions; everything else is a callee. Step order is REQ-32; the table is the contract for the `POST /requests` handler.

| Step | Name | Executed by | Calls | Fact produced | Terminal outcome |
|---|---|---|---|---|---|
| 1 | Authn | C8 + C3 + C4 | `session.Load`, `gh.VerifyUser` (60 s cache, A-25) | verified `User` | no/invalid session → 302 `/` (no audit); revoked token (401) → clear cookie, 302 `/?notice=session_expired` (no audit) |
| 1a | CSRF | C8 + C3 | `session.CheckCSRF` | — | 403, plain warn line, **no audit** (A-11) |
| 1b | HTTP rate limit | C8 + C7 | `rl.HTTPCheck` (1/6 s, burst 5, A-15) | ok / retry-after | 429 result page, `DENIED`/`RATE_LIMITED` + audit |
| 2 | Parse | C8 | `web.ParsePRURL` + reason validation (REQ-3) | `PRRef` | 400 form re-render, `DENIED`/`INVALID_REQUEST` + audit (A-11) |
| 3 | Installation | C8 + C4 | `gh.InstallationID` (App JWT, GraphQL, A-3) | `Installation` | `NOT_INSTALLED` → 200 result + audit |
| 4 | PR state | C8 + C4 | `gh.FetchPR` (installation token) | `PR` | 404 or not-OPEN/draft-blocked → `PR_NOT_OPEN` (A-49) → 200 + audit |
| 5 | Author | C8 (via `Decide`) | — (derived from step-4 `PR`) | — | `REQUIRE_AUTHOR=true` + mismatch → `NOT_AUTHOR` → 200 + audit |
| 6 | Permission | C8 + C4 | `gh.CheckWriteAccess` (installation token, GraphQL, pagination cap A-12) | `PermissionCheck` | not WRITE/MAINTAIN/ADMIN (A-7) → `NO_WRITE_ACCESS` → 200 + audit |
| 7 | Idempotency | C8 + C4 + C5 | `gh.ListAppReviews`, `policy.ClassifyPrior` (A-5) | `Prior` | current-head match → `ALREADY_APPROVED` (friendly) → 200 + audit; stale → proceed with hint |
| 8 | Cooldowns | C8 + C7 | `rl.CheckUser` + `rl.CheckRepo` (non-consuming, A-13) | `Cooldowns` | either exceeded → `COOLDOWN` + retry-after → 200 + audit |
| 9 | Approve | C8 + C4 + C7 | `rl.ConsumeUser`+`rl.ConsumeRepo` (A-13: only step-9 consumers), `gh.Approve` (25 s deadline, A-18) | review URL / `APIError` | success → `APPROVED` → success page + audit; GitHub failure → `ERROR` (mapped) → 200 + audit |
| 10 | Audit | C8 + C6 | `au.Emit` — one synchronous `slog` line (REQ-19) | 1 JSON event | — |

Invariant: **exactly one audit event per request on every terminal path except** no-session redirect, CSRF 403, and `/login/callback` pages (A-11). The 25 s per-request deadline (A-18) is set by C8 at step 2 and bounds all subsequent GitHub calls. No locking anywhere in the path (REQ-34/R10); duplicates are bounded by step 7 on the GitHub side.

### Components

Fourteen components. Each lists concrete files (the single source for the File Ownership Map), what it owns, and what it explicitly does NOT own.

#### C0 — Scaffold (repo-level build files)

- **Files:** `go.mod`, `go.sum`, `.gitignore`, `.golangci.yml`, `Makefile` (A-48, optional).
- **Owns:** Go module definition (module `forgejo.tailf3731.ts.net/gigawhat/autopen`, `go 1.27`, REQ-21); dependency set + versions (A-36: latest stable at scaffold time, recorded in `go.mod`/`go.sum`); lint config; ignore rules; optional make wrapper for AGENTS.md commands.
- **Does NOT own:** any application code, any test, any file under `internal/`, `cmd/`, `docs/`, `deploy/`, `.forgejo/`.
- **REQs:** REQ-21 (module/stack); gates the build/test/lint commands for every other component.

#### C1 — GitHub API spike (REQ-55, critical path)

- **Files:** `docs/notes/spike-github-api.md` (findings), `test/fixtures/*.json` (captured real responses — A-45/A-50). Spike *code* is throwaway: a scratch module outside the repo; it never ships in the main module.
- **Owns:** running the real-GitHub verifications the PRD mandates: OAuth web-flow endpoints (A-1), App `APPROVE` satisfying required-review protection/rulesets (A-2), GraphQL `installation` field shape (A-3), collaborator-role query shape (A-4), App review author identity (A-5), exact App permission matrix (A-6). Records results + response fixtures.
- **Does NOT own:** any production code; if A-2 fails (App approval doesn't satisfy required reviews), the spike **escalates to the PRD owner before C4's approval work starts** — everything else proceeds (audit §5).
- **REQs:** REQ-55; feeds C4 (shapes) and C13 (fixtures).

#### C2 — `internal/config`

- **Files:** `internal/config/config.go`, `internal/config/config_test.go`.
- **Owns:** env parsing + fail-fast startup validation; derived values (A-16 web host + GraphQL endpoint); the complete env-var contract (REQ-43 + A-1 = 13 vars, below). **Single-writer hotspot** (audit §5): every env var in the system is declared here; no other component reads `os.Getenv`.
- **Does NOT own:** business logic, I/O beyond env, any other package's concerns.
- **REQs:** REQ-2 (client id/secret, A-1), REQ-23, REQ-25 (`GITHUB_API_BASE`), REQ-41 (validation: 32-byte base64 key, parseable PEM), REQ-43, REQ-2 (A-16 derivation).
- **Env contract (pinned, full list — 13 vars):**

| Var | Required | Default | Validation (pinned) |
|---|---|---|---|
| `GITHUB_APP_ID` | yes | — | integer |
| `GITHUB_APP_PRIVATE_KEY` | yes | — | PEM block, parseable as RSA or ECDSA private key |
| `GITHUB_API_BASE` | no | `https://api.github.com` | URL with host; path is `/` or `/api/v3` (A-16) |
| `GITHUB_CLIENT_ID` | yes (A-1) | — | non-empty (owner ack pending per audit) |
| `GITHUB_CLIENT_SECRET` | yes (A-1) | — | non-empty; **never logged, never in URLs** (REQ-41) |
| `SESSION_KEY` | yes | — | base64 decoding to exactly 32 bytes (REQ-43/41) |
| `REQUIRE_AUTHOR` | no | `false` | bool (`strconv.ParseBool`) |
| `PERMISSION_AFFILIATION` | no | `direct` | `direct` \| `all` (case-insensitive; A-8: both parse, `all` documented not E2E-tested) |
| `ALLOW_DRAFTS` | no | `true` | bool |
| `RATE_USER_PER_HOUR` | no | `5` | integer ≥ 1 |
| `RATE_REPO_PER_HOUR` | no | `20` | integer ≥ 1 |
| `ADDR` | no | `:8080` | valid `host:port` |
| `LOG_LEVEL` | no | `info` | `debug` \| `info` \| `warn` \| `error` |

#### C3 — `internal/session`

- **Files:** `internal/session/session.go`, `internal/session/state.go`, `internal/session/session_test.go`, `internal/session/state_test.go`.
- **Owns:** AES-256-GCM envelope (REQ-36); session cookie set/load/clear with `HttpOnly`/`Secure`/`SameSite=Lax`, 8 h TTL; OAuth `state` cookie (A-21, 10 min); CSRF token generation + constant-time check (REQ-37). Key is passed as an argument — no `config` import.
- **Does NOT own:** GitHub calls, HTTP handlers, config access. The cookie is never trusted alone (REQ-7) — enforcement lives in C8 (which always re-verifies via C4).
- **REQs:** REQ-2 (token carried in encrypted cookie), REQ-36, REQ-37, REQ-38 (clear), A-21, A-25 (session side), A-42 (names/attrs).

#### C4 — `internal/githubapp`

- **Files:** `internal/githubapp/client.go` (constructor, App JWT), `oauth.go` (`ExchangeCode`, `VerifyUser` + 60 s cache), `install.go` (`InstallationToken` 1 h cache, `InstallationID` GraphQL A-3), `pr.go` (`FetchPR`), `permission.go` (`CheckWriteAccess` A-4/A-12), `reviews.go` (`ListAppReviews`, `Approve`, `BuildReviewBody`, marker), `app.go` (`AppSlug`), `client.go`/`*_test.go` (unit).
- **Owns:** **all GitHub traffic** (REST via `google/go-github`, GraphQL via `shurcooL/githubv4`, both against `GITHUB_API_BASE`/derived endpoints — REQ-25); token lifecycles (App JWT 10 min; installation token 1 h cached/55 min refresh; user-token verify 60 s cache keyed `SHA-256(token)`, A-25); GitHub error surfacing (`APIError`: status, `X-GitHub-Request-Id`, `Retry-After`); the review body template + marker (REQ-6, A-14); App slug for identity matching (A-44).
- **Does NOT own:** policy decisions (returns raw API shapes; C8 maps them to policy types), rendering, rate limiting, audit emission, and it does **not** import `internal/policy`. The user token is used for `GET /user` only (REQ-2 identity-only invariant); the source code is never fetched (REQ-20).
- **REQs:** REQ-2, REQ-7, REQ-20, REQ-25, REQ-26, REQ-27, REQ-28, REQ-29, REQ-31, REQ-33, REQ-40.

#### C5 — `internal/policy` (pure core)

- **Files:** `internal/policy/types.go` (Outcome/Code/Permission enums, input/decision types), `internal/policy/policy.go` (`Decide`, `ClassifyPrior`), `internal/policy/permission.go` (`ParsePermission`, `AllowsWrite`), `internal/policy/policy_test.go`, `internal/policy/permission_test.go` (exhaustive tables, REQ-52).
- **Owns:** the pure decision function (REQ-24, no I/O); the canonical denial/outcome `Code` enum (REQ-9 + A-11 — **single-writer hotspot**); the abstract permission level enum (A-4); permission semantics (A-7: WRITE/MAINTAIN/ADMIN pass); staleness classification (REQ-11, A-10); the `Decide` walk contract (A-37).
- **Does NOT own:** message text (C8 renders templates from `Decision` data), any I/O, any import of other internal packages (stdlib only).
- **REQs:** REQ-4, REQ-9, REQ-10, REQ-11, REQ-13, REQ-24, REQ-27, REQ-28 (check semantics), REQ-30 (cooldown step), REQ-32 (walk order).

#### C6 — `internal/audit`

- **Files:** `internal/audit/event.go` (`Event` struct = A-19 schema), `internal/audit/emitter.go` (`Emit`), `internal/audit/audit_test.go`.
- **Owns:** the single event shape (REQ-14); field semantics + omission rules (A-39/A-40); `msg=break_glass`; one synchronous `slog.Info` per request (REQ-19); the append-only invariant (REQ-16: no update/delete path exists anywhere in the service).
- **Does NOT own:** deciding outcomes (C5), timing of emission (C8), logger setup (C9), any I/O beyond the handed-in `*slog.Logger`.
- **REQs:** REQ-14, REQ-15, REQ-16, REQ-18 (lines carry `request_id`), REQ-19, REQ-20, REQ-32 (one per path).

#### C7 — `internal/ratelimit`

- **Files:** `internal/ratelimit/limiter.go`, `internal/ratelimit/limiter_test.go`.
- **Owns:** per-user + per-repo token buckets (rate N/h, burst N, `golang.org/x/time/rate` — REQ-30) with non-consuming check + consuming take (A-13/A-38); the HTTP-level limiter (1/6 s, burst 5, hard-coded, A-15); bounded memory (idle eviction, A-38).
- **Does NOT own:** decisions (returns `ok`/`retryAfter`; C5 renders `COOLDOWN`), config imports (values passed via `New`), correctness guarantees beyond R5 (in-memory; reset on restart accepted; single replica keeps it exact — REQ-1).
- **REQs:** REQ-22 (the only in-memory state), REQ-30, REQ-39, A-13, A-15.

#### C8 — `internal/web` (orchestrator)

- **Files:** `internal/web/server.go` (route table), `middleware.go` (request-id → security headers A-33 → metrics), `home.go` (`GET /`), `oauth.go` (`GET /login/callback`), `requests.go` (`POST /requests` lifecycle), `parse.go` (`ParsePRURL` + reason validation, pure), `pages.go` (form/result/success/notice render + pinned messages), `metrics.go` (A-46), `embed.go` (`//go:embed templates static`), `templates/{base,form,result,success,notice}.tmpl`, `static/style.css`, `parse_test.go`, `home_test.go`, `oauth_test.go` (unit, incl. REQ-52 parser tables).
- **Owns:** all HTTP handlers + the middleware chain; lifecycle orchestration (the table above: ordering, short-circuit, audit emission, status mapping A-40); `PRRef` parsing (REQ-3/A-16); template rendering (auto-escaping = the REQ-20 render-side of reason privacy); `/healthz` `/readyz` (A-23), `/metrics` (A-46), `/logout` (A-24), `/static` (A-33).
- **Does NOT own:** policy logic (calls `Decide`), GitHub calls (calls C4), cookie crypto (calls C3), config semantics (consumes `config.Config`), quota accounting (calls C7).
- **REQs:** REQ-1, REQ-2, REQ-3, REQ-5, REQ-6 (invokes body builder), REQ-8, REQ-9, REQ-12, REQ-21, REQ-22, REQ-23, REQ-32, REQ-33, REQ-34, REQ-35, REQ-38, REQ-39, REQ-42, REQ-44, REQ-45.

#### C9 — `cmd/autopen`

- **Files:** `cmd/autopen/main.go`.
- **Owns:** wiring (`config.Load` → slog JSON handler to stdout (REQ-18) → `ratelimit.New` + `Start(ctx)` sweep → `githubapp.New` → `audit.NewEmitter` → `web.New(..., shuttingDown)`); graceful shutdown: `SIGINT`/`SIGTERM` → `server.Shutdown(ctx, 25 s)` (A-27) + `shuttingDown` flag feeding `/readyz` (REQ-46); exit codes.
- **Does NOT own:** handlers, business logic, config rules.
- **REQs:** REQ-1, REQ-18, REQ-41 (env injection), REQ-46.

#### C10 — Deployment

- **Files:** `Dockerfile` (A-29), `deploy/k8s/namespace.yaml`, `configmap.yaml`, `secret.yaml`, `deployment.yaml`, `service.yaml`, `ingress.yaml`, `pdb.yaml` (A-27/A-28/A-47 — 7 plain-YAML files, placeholder convention below).
- **Owns:** multi-stage image `golang:1.27` → `gcr.io/distroless/static-debian12:nonroot`, `CGO_ENABLED=0`, port 8080 (A-29; **no registry push** — OOS-22); Deployment `replicas: 1` (REQ-1), probes (REQ-44), resources 50m/64Mi req, 500m/128Mi lim (A-27), non-root, read-only root fs, `terminationGracePeriodSeconds: 30` (A-27); Secret = `GITHUB_APP_PRIVATE_KEY`, `GITHUB_CLIENT_SECRET`, `SESSION_KEY`; ConfigMap = the other 10 vars (REQ-41/43); Ingress TLS with **only `/`** exposed (A-47: `/metrics`, `/healthz`, `/readyz` reachable in-cluster only — REQ-45, A-23); PDB `maxUnavailable: 1` (A-28).
- **Does NOT own:** image publishing/CD (OOS-22), Helm/NetworkPolicy/ServiceMonitor (OOS-21), HSTS (Ingress-concern, OOS-21), multi-replica/HPA (OOS-13).
- **REQs:** REQ-1, REQ-2 (Secret), REQ-41, REQ-42 (TLS for `Secure` cookies), REQ-44, REQ-45, REQ-47, REQ-48, REQ-49 (stdout only).
- **Placeholder convention (pinned by this doc):** every cluster-specific value (namespace, registry/image, hostname, TLS issuer, ingress class) is a `__UPPER_SNAKE_PLACEHOLDER__` token, each documented once in `docs/runbook.md` (C11). Manifests stay valid YAML for `kubectl apply` after substitution.

#### C11 — Documentation

- **Files:** `README.md` (replaces stub, REQ-50), `docs/runbook.md` (REQ-51, AGENTS.md path), `docs/notes/architecture-and-contracts.md` (this file — planning reference after merge).
- **Owns:** README = what/why/quickstart (App install → submit → where logs go) + link to runbook; runbook = GitHub App creation (permission matrix A-6, callback URL registration, client secret handling) + installation, k8s deployment incl. placeholder table, the code-owner caveat (REQ-8, static text A-22), log-pipeline retention ≥ 13 months + immutability + HA (REQ-16/49, R7), GHES via `GITHUB_API_BASE` (A-16), drain/PDB note (A-28).
- **Does NOT own:** code, `docs/PRD.md` (frozen; changes need the PRD owner), `AGENTS.md` (frozen; the A-35 pointer fix is a later docs change, not MVP), the audit doc (frozen reference).
- **REQs:** REQ-8, REQ-16, REQ-40, REQ-48, REQ-49, REQ-50, REQ-51.

#### C12 — CI

- **Files:** `.forgejo/workflows/ci.yml` (A-30).
- **Owns:** Forgejo Actions workflow: `go build ./...`, `go vet ./...`, `go test -race ./...`, `golangci-lint run` (version pinned in the workflow; AGENTS.md commands, REQ-52/53 run here); gated E2E job (REQ-54) that runs only when its secrets are present (A-30: runner availability unverified — verify on this card).
- **Does NOT own:** image publishing/CD (OOS-22), lint rules (C0's `.golangci.yml`), test code (C5/C8/C13).
- **REQs:** REQ-17 (no-secrets assertion runs in CI), REQ-53 (integration in CI), REQ-54 (gated E2E).

#### C13 — Test suite (integration + E2E + fixtures)

- **Files:** `internal/web/web_test.go`, `internal/web/fakes_test.go` (both C13; distinct from C8's unit tests), `e2e/e2e_test.go`, `test/fixtures/*.json` (written by C1, read-only for C13).
- **Owns:** httptest integration of the **full stack** — real `config`/`session`/`githubapp`/`policy`/`audit`/`ratelimit` wired with `GitHubAPIBase` pointed at a TLS `httptest` fake GitHub (REST + GraphQL + OAuth endpoints; A-51), full flow login → submit, asserting the exact approval call + the exact audit JSON **for every outcome code**, plus the security regression set (REQ-53): CSRF token, cookie flags, OAuth `state`, no-secrets-in-logs (A-32: assert absence of PEM fragments, `SESSION_KEY` raw+base64, client secret, fake-issued tokens, cookie values); gated E2E (REQ-54, A-31): throwaway-account user token from a CI secret, session built with `internal/session` + test key, **no test-only hooks in production code**, asserting the review appears and a non-writer is denied.
- **Does NOT own:** unit tests (each package's component owns its own `_test.go` — C2, C5, C7, C8), fixtures' *content* (C1 captures them), CI wiring (C12).
- **REQs:** REQ-17, REQ-52 (as consumer of package tests via CI), REQ-53, REQ-54.

### Requirement → component traceability (all 55)

| REQ | Component(s) | Primary file(s) |
|---|---|---|
| REQ-1 | C9, C10 | `cmd/autopen/main.go`; `deploy/k8s/deployment.yaml` |
| REQ-2 | C3, C4, C8, C2, C10 | `internal/session/session.go`; `internal/githubapp/oauth.go`, `install.go`; `internal/web/oauth.go`; `internal/config/config.go`; `deploy/k8s/secret.yaml` |
| REQ-3 | C8 | `internal/web/parse.go`, `templates/form.tmpl` |
| REQ-4 | C5, C2, C8 | `internal/policy/policy.go`; `internal/config/config.go`; `internal/web/pages.go` |
| REQ-5 | C8, C4 | `internal/web/requests.go` (25 s ctx, A-18); `internal/githubapp/reviews.go` |
| REQ-6 | C4, C8 | `internal/githubapp/reviews.go` (`BuildReviewBody`) |
| REQ-7 | C4, C3, C8 | `internal/githubapp/oauth.go` (60 s cache); `internal/session/session.go` |
| REQ-8 | C8, C11 | `internal/web/templates/success.tmpl`; `docs/runbook.md` |
| REQ-9 | C5, C6, C8, C13 | `internal/policy/types.go`; `internal/audit/event.go`; `internal/web/pages.go`; `internal/web/web_test.go` |
| REQ-10 | C5, C6 | `internal/policy/policy.go`; `internal/audit/event.go` |
| REQ-11 | C5, C4, C8, C6 | `internal/policy/policy.go` (`ClassifyPrior`); `internal/githubapp/reviews.go`; `internal/web/pages.go`; `internal/audit/event.go` |
| REQ-12 | C4, C8, C6 | `internal/githubapp/install.go`; `internal/web/requests.go`; `internal/audit/event.go` |
| REQ-13 | C5, C4 | `internal/policy/permission.go`; `internal/githubapp/permission.go` |
| REQ-14 | C6, C8, C11 | `internal/audit/emitter.go`; `internal/web/requests.go`; `docs/runbook.md` |
| REQ-15 | C6, C4 | `internal/audit/event.go`; `internal/githubapp/permission.go` |
| REQ-16 | C6, C11 | `internal/audit/emitter.go` (invariant); `docs/runbook.md` |
| REQ-17 | C13, C12, C6 | `internal/web/web_test.go` (A-32); `.forgejo/workflows/ci.yml` |
| REQ-18 | C9, C8, C6, C2 | `cmd/autopen/main.go`; `internal/web/middleware.go` |
| REQ-19 | C6 | `internal/audit/emitter.go` |
| REQ-20 | C6, C8 | `internal/audit/event.go`; `internal/web/pages.go` |
| REQ-21 | C0, C8 | `go.mod`; `internal/web/*` |
| REQ-22 | C7, C4 | `internal/ratelimit/limiter.go`; `internal/githubapp/install.go`, `oauth.go` (mandated caches, A-25) |
| REQ-23 | C0–C8 | the package layout itself |
| REQ-24 | C5 | `internal/policy/policy.go` + `policy_test.go` |
| REQ-25 | C4, C2 | `internal/githubapp/client.go` |
| REQ-26 | C4, C5, C8, C1 | `internal/githubapp/install.go`; `internal/policy/types.go`; `internal/web/requests.go`; `test/fixtures/` |
| REQ-27 | C5, C4, C2 | `internal/policy/policy.go`; `internal/githubapp/pr.go` |
| REQ-28 | C4, C5, C2, C1 | `internal/githubapp/permission.go`; `internal/policy/permission.go`; `internal/config/config.go` |
| REQ-29 | C4, C5, C1, C8 | `internal/githubapp/reviews.go`; `internal/policy/policy.go`; `test/fixtures/` |
| REQ-30 | C7, C5, C2 | `internal/ratelimit/limiter.go`; `internal/policy/types.go` |
| REQ-31 | C4, C8, C6 | `internal/githubapp/reviews.go` (`Approve`) |
| REQ-32 | C8, C5 | `internal/web/requests.go`; `internal/policy/policy.go` |
| REQ-33 | C4, C8, C6 | `internal/githubapp/client.go` (`APIError`); `internal/web/requests.go`; `internal/audit/event.go` |
| REQ-34 | C8, C7 | no-locking invariant in `internal/web/requests.go` |
| REQ-35 | C8, C10 | `internal/web/server.go`; `deploy/k8s/ingress.yaml` |
| REQ-36 | C3 | `internal/session/session.go` |
| REQ-37 | C3, C8 | `internal/session/state.go`; `internal/web/{home,oauth,requests}.go` |
| REQ-38 | C8, C3, C4 | `internal/web/oauth.go`, `requests.go`; `internal/session/session.go` (clear) |
| REQ-39 | C7, C8 | `internal/ratelimit/limiter.go` (`HTTPCheck`); `internal/web/requests.go` |
| REQ-40 | C4, C11, C2 | `internal/githubapp/oauth.go` (`read:user`); `docs/runbook.md` (matrix, A-6) |
| REQ-41 | C2, C10, C9 | `internal/config/config.go`; `deploy/k8s/secret.yaml` |
| REQ-42 | C8, C10 | `internal/web/middleware.go` (A-33); `deploy/k8s/ingress.yaml` (TLS) |
| REQ-43 | C2, C10 | `internal/config/config.go` (13-var table above); `deploy/k8s/configmap.yaml` |
| REQ-44 | C8, C10 | `internal/web/server.go`; `deploy/k8s/deployment.yaml` (probes) |
| REQ-45 | C8, C10 | `internal/web/metrics.go` |
| REQ-46 | C9 | `cmd/autopen/main.go` |
| REQ-47 | C10 | `Dockerfile` |
| REQ-48 | C10, C11 | `deploy/k8s/*.yaml`; `docs/runbook.md` |
| REQ-49 | C11, C10 | `docs/runbook.md`; `deploy/k8s/deployment.yaml` (stdout) |
| REQ-50 | C11 | `README.md` |
| REQ-51 | C11 | `docs/runbook.md` |
| REQ-52 | C5, C8, C2, C13 | `internal/policy/*_test.go`; `internal/web/parse_test.go`; `internal/config/config_test.go` |
| REQ-53 | C13, C12, C1 | `internal/web/web_test.go`; `.forgejo/workflows/ci.yml`; `test/fixtures/` |
| REQ-54 | C13, C12 | `e2e/e2e_test.go`; `.forgejo/workflows/ci.yml` |
| REQ-55 | C1 → C4, C13 | `docs/notes/spike-github-api.md`; `test/fixtures/*.json` |


---

## Data Model

### Persistence choice

**The service persists nothing** (OOS-3, REQ-22, REQ-1). It is a single stateless binary; the only durable record is the structured JSON audit event written to stdout, whose persistence, immutability, and retention (≥ 13 months) are properties of the cluster log pipeline, documented in `docs/runbook.md` (C11; REQ-16/49).

**Migration approach: not applicable** — there is no database, no schema, and therefore no migration step in the MVP (audit §4: "No migrations (none needed: no database, OOS-3)"). Any future store is v2.0 territory (OOS-16) and would introduce its own migration story there.

### In-service state (complete inventory)

REQ-22 permits exactly two kinds of in-memory state: rate limiting (C7) and the two PRD-mandated caches (C4, A-25). **Nothing else is stored.** All other entities below are request-scoped values that live only for the duration of one HTTP request.

### Entities

| Entity | Storage / lifetime | Fields (type — constraint — source) |
|---|---|---|
| **Session** | encrypted cookie (`autopen_session`), 8 h TTL (REQ-36) | `login` string — from verified `GET /user`; `userId` int64 — from `GET /user`; `token` string — user OAuth access token (identity-only use, REQ-2); `csrf` string — 32 hex, `crypto/rand`; `iat`/`exp` RFC 3339 — `exp = iat + 8 h`. Envelope: `base64(nonce ‖ AES-256-GCM ciphertext+tag)`, key `SESSION_KEY` (32 bytes) |
| **OAuthState** | encrypted cookie (`autopen_oauth_state`), 10 min TTL (A-21) | `nonce` string — 32 hex random. Same envelope/key as Session. Cleared on callback |
| **PRRef** | request-scoped (C8 parse output) | `owner` string — lowercased, `^[a-z0-9](?:[a-z0-9-]{0,37}[a-z0-9])?$`; `repo` string — `^[a-z0-9._-]{1,100}$`; `number` int — 1..9999999999; `url` string — canonical form (A-43) |
| **GitHub PR** | request-scoped (C4 `FetchPR`) | `number` int; `title` string; `state` string — `open`/`closed`/`merged`; `draft` bool; `author` {`login` string, `id` int64}; `headSHA` string — 40 hex; `url` string — API-supplied |
| **Installation** | request-scoped (C4 `InstallationID`, App JWT) | `id` int64 — installation ID (drives token call); `found` bool — `false` = null/not-visible ⇒ `NOT_INSTALLED` (REQ-26) |
| **PermissionCheck** | request-scoped (C4 `CheckWriteAccess` → C8 maps) | `level` policy enum — `none`/`read`/`triage`/`write`/`maintain`/`admin` (A-4; parsed from raw GitHub value by `policy.ParsePermission`); `found` bool — requester present in results |
| **Prior** | request-scoped (C5 `ClassifyPrior` over reviews) | `state` — `none` / `current` / `stale` (A-10: `current` = App review with `commit_id == head.sha`; `stale` = App review on older `commit_id`) |
| **Cooldowns** | request-scoped (C7 non-consuming check) | `userOK` bool; `repoOK` bool; `retryAfter` duration — max of the two failing windows (A-13) |
| **Decision** | request-scoped (C5 `Decide` output) | `outcome` — `APPROVED`/`DENIED`/`ERROR` (ERROR is produced by C8 from API failures, never by `Decide`); `code` — `Code` enum; `retryAfter` duration; `shortSHA` string — first 7 of `headSHA` (for the `ALREADY_APPROVED` message, A-10); `permission` — `PermissionCheck` (for the `NO_WRITE_ACCESS` message, A-9); `prior` — `Prior` (for the stale hint, A-10); `complete` bool (A-37) |
| **AuditEvent** | stdout → log pipeline (durable; REQ-16/49) | full schema below (A-19) |
| **RateLimitState** | in-memory map, evicted (C7) | key `u:<userID>` / `r:<lowercased owner/repo>` / `h:<userID>` → token bucket `{rate: N/h, burst: N, tokens float64, lastRefill}`; HTTP limiter `h:` uses rate 1/6 s, burst 5 (A-15). Eviction: idle > 2 h, sweep 15 min (A-38) |
| **InstallationToken cache** | in-memory map, 55 min TTL (C4) | key installation ID int64 → `{token string, issuedAt time}`. Refreshed 5 min before GitHub's 1 h expiry (REQ-25) |
| **UserVerify cache** | in-memory map, 60 s TTL (C4) | key `hex(SHA-256(token))` (never the raw token — A-25) → `{user, verifiedAt}` (REQ-7) |

### Relationships

- Session 1—N requests; every request 1—1 Decision 1—1 AuditEvent (REQ-19: exactly one event per request, no update/delete path, REQ-16).
- Repository 1—1 Installation (per GitHub; `found` is false outside scope — REQ-12).
- PR 1—N Reviews; App-authored reviews N—1 Prior (classification, REQ-29).
- RateLimitState entries are keyed by user ID (not login — A-13) and lowercased `owner/repo` (A-13/A-43); the key spaces are disjoint (`u:`, `r:`, `h:` prefixes).
- Caches (token/verify) are keyed by GitHub identifiers, never by cookie values or raw tokens.

### Invariants (enforced by design, asserted by C13)

1. No code path mutates or deletes an audit event (append-only by construction, REQ-16).
2. The only mutable state in the process is RateLimitState + the two mandated caches (REQ-22, A-25); everything else is request-scoped.
3. Secrets (`GITHUB_APP_PRIVATE_KEY`, `SESSION_KEY`, `GITHUB_CLIENT_SECRET`, any token, any cookie value) never appear in any log line (REQ-17; A-32 asserts in CI).
4. Source code is never fetched (REQ-20); the only user text that enters logs is the requester's own reason.

---

## Interfaces / APIs

### HTTP API

| Method | Path | Auth | Request | Response | Audit |
|---|---|---|---|---|---|
| GET | `/` | — | — | unauth: set `autopen_oauth_state` cookie + 302 → `{web}/login/oauth/authorize?client_id={id}&scope=read:user&state={state}` (A-1; no `redirect_uri` — the App-registered callback is authoritative); auth: 200 form (`pr_url`, `reason`, hidden `csrf`, logout button) | no |
| GET | `/login/callback` | — | `?code=&state=` or `?error=access_denied` | `error` → 200 friendly cancelled page, no session; state mismatch/absent → 400 plain error page, no session; success → validate state cookie, `ExchangeCode`, `VerifyUser` (401 → friendly page, no session), set session (8 h), clear state, 302 `/` (or `/?notice=...`) | no (A-11) |
| POST | `/requests` | session + CSRF | form `pr_url`, `reason` (10–5000 runes), `csrf` | lifecycle (table above) + status mapping (A-40) | one event on all terminal paths except CSRF 403 / no-session 302 |
| POST | `/logout` | session + CSRF | form `csrf` | clear session cookie (`Max-Age=0`), 302 `/` (A-24) | no |
| GET | `/healthz` | none | — | 200 `ok` (always; liveness) | no |
| GET | `/readyz` | none | — | 200 `ready` iff config valid + key parsed + not shutting down; else 503 `unready`; **no GitHub calls** (A-23, OOS-24) | no |
| GET | `/metrics` | none (in-cluster only, A-47) | — | Prometheus text (below) | no |
| GET | `/static/style.css` | none | — | embedded CSS (`embed`, A-33), `text/css` | no |

**Middleware chain (pinned order, C8):** request-id (16 hex from `crypto/rand` per request; child logger + `X-Request-Id` response header — REQ-18, A-20) → security headers (below) → metrics (A-46) → route. Applies to every route including unauthenticated and probes.

**Status mapping (pinned, A-40):** no session → 302; CSRF failure → **403** (no audit); `INVALID_REQUEST` → **400** + form re-render with inline error + values preserved; `RATE_LIMITED` → **429** + `Retry-After` header + result page; all other denials (`NOT_INSTALLED`, `PR_NOT_OPEN`, `NOT_AUTHOR`, `NO_WRITE_ACCESS`, `ALREADY_APPROVED`, `COOLDOWN`) and `ERROR` → **200** result page; success → 200 success page. Rationale: a denial is a normal business outcome, not a transport failure; 4xx is reserved for malformed requests.

**Result routing (pinned, A-41):** the result/success page is rendered **in the `POST /requests` response** — there is no `GET /result` route. The service is stateless (OOS-3): no store exists to look a request up by ID, and a URL-carried decision would leak outcomes to referrers and browser history.

**Security headers (pinned, A-33, REQ-42):** `Content-Security-Policy: default-src 'none'; style-src 'self'; img-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'` · `X-Content-Type-Options: nosniff` · `Referrer-Policy: no-referrer`. No inline script or style in any template.

**Cookie attributes (pinned, A-42):** both cookies: `Path=/`, `HttpOnly`, `Secure`, `SameSite=Lax`; `autopen_session` `Max-Age=28800` (8 h, REQ-36), `autopen_oauth_state` `Max-Age=600` (A-21).

### Package contracts (Go signatures)

The exact exported API each component must expose. Implementations may add unexported helpers; nothing here may be missing or renamed without a docs change.

**C2 — `internal/config`**
```go
type Affiliation string          // "direct" | "all"
type Level string                // "debug" | "info" | "warn" | "error"

type Config struct {
    GitHubAppID           int64
    GitHubAppPrivateKey   []byte // PEM source (REQ-41: never logged)
    GitHubClientID        string // A-1
    GitHubClientSecret    string // A-1 (never logged, never in URLs)
    GitHubAPIBase         string // default https://api.github.com
    GitHubWebHost         string // derived (A-16): api.github.com → github.com; https://<h>/api/v3 → https://<h>
    GitHubGraphQLURL      string // derived (A-16): <apiBase minus /api/v3> + /graphql
    SessionKey            []byte // exactly 32 bytes
    RequireAuthor         bool
    PermissionAffiliation Affiliation
    AllowDrafts           bool
    RateUserPerHour       int
    RateRepoPerHour       int
    Addr                  string
    LogLevel              Level
}

func Load() (Config, error)      // env only; fails fast; validates every row of the C2 table
func (c Config) Valid() error    // re-check; used by /readyz
```

**C3 — `internal/session`** (stdlib only; key passed in)
```go
type Session struct {
    Login     string
    UserID    int64
    Token     string // user OAuth token — identity-only use (REQ-2)
    CSRF      string // 32 hex
    IssuedAt  time.Time
    ExpiresAt time.Time // = IssuedAt + 8 h (REQ-36)
}

const SessionCookieName = "autopen_session"     // A-42
const StateCookieName   = "autopen_oauth_state" // A-42

func New(login string, userID int64, token string, key []byte) (*Session, error)
func Deserialize(raw string, key []byte) (*Session, error) // AES-256-GCM; err on tamper/expiry
func (s *Session) Set(w http.ResponseWriter)   // full flags (A-42)
func (s *Session) Clear(w http.ResponseWriter)
func Load(r *http.Request, key []byte) (*Session, error)
func NewState(key []byte) (string, error)      // 10-min nonce cookie value (A-21)
func ValidateState(raw string, key []byte) error
func ClearState(w http.ResponseWriter)
func GenerateCSRF() string                     // crypto/rand, 32 hex
func CheckCSRF(sessionTok, formTok string) bool // subtle.ConstantTimeCompare
```

**C4 — `internal/githubapp`** (imports `config`; all methods take `context.Context` and return GitHub-shaped types)
```go
type User   struct { Login string; ID int64 }
type PR     struct { Number int; Title, State string; Draft bool; Author User; HeadSHA, URL string }
type Review struct { ID int64; AuthorLogin, AuthorType, CommitID, Body, HTMLURL string; CreatedAt time.Time }

type APIError struct {
    Status       int               // 401/403/404/409/422/429/5xx
    RequestID    string            // X-GitHub-Request-Id (may be "")
    RetryAfter   time.Duration     // from Retry-After header (may be 0)
    Msg          string
}
func (e *APIError) Error() string

var (
    ErrTokenInvalid    = errors.New(...) // 401 from GET /user (REQ-38)
    ErrLookupTruncated = errors.New(...) // collaborator pagination cap hit (A-12)
)

func New(cfg config.Config) *Client // builds REST + GraphQL clients against derived endpoints (A-16); test PEMs/base URLs work here (A-51)

// App identity
func (c *Client) AppJWT() (string, error)                       // RS256, iss=AppID, 10-min TTL (pinned)
func (c *Client) AppSlug(ctx context.Context) (string, error)   // GET /app, cached in-process (A-44)

// OAuth (user) — the A-1 web flow
func (c *Client) ExchangeCode(ctx context.Context, code string) (token string, err error)
    // POST {web}/login/oauth/access_token, form: client_id, client_secret, code → access_token
func (c *Client) VerifyUser(ctx context.Context, token string) (User, error)
    // GET /user with the user token; 60 s cache keyed SHA-256(token) (REQ-7, A-25); 401 → ErrTokenInvalid

// App tokens + installation
func (c *Client) InstallationToken(ctx context.Context, installationID int64) (string, error)
    // POST /app/installations/{id}/access_tokens (App JWT); 1 h token, cached 55 min
func (c *Client) InstallationID(ctx context.Context, owner, repo string) (id int64, found bool, err error)
    // GraphQL repository { installation { id } } via App JWT (A-3; spike-pinned shape);
    // null / repo-not-visible → found=false, err=nil; transport/API error → err

// Repo reads + permission (installation token)
func (c *Client) FetchPR(ctx context.Context, owner, repo string, number int) (PR, error) // 404 → *APIError
func (c *Client) CheckWriteAccess(ctx context.Context, owner, repo, login string, aff config.Affiliation) (rawLevel string, found bool, err error)
    // GraphQL collaborator query (A-4, spike-pinned; prefer login-filtered shape); paginated 100/page,
    // hard cap 10 pages (A-12) → ErrLookupTruncated; rawLevel = GitHub enum lowercased ("write", …) or ""
func (c *Client) ListAppReviews(ctx context.Context, owner, repo string, number int) ([]Review, error)

// Approval (installation token)
func (c *Client) Approve(ctx context.Context, owner, repo string, number int, commitID, body string) (reviewHTMLURL string, err error)
    // POST /repos/{o}/{r}/pulls/{n}/reviews {event: "APPROVE", body, commit_id} (commitID = step-4 head.sha, A-17)

// Review body (pure — REQ-6, A-14)
const ReviewMarkerLine = "🚨 break-glass approval via autopen"
func BuildReviewBody(login, reason, requestID string) string
    // exactly: ReviewMarkerLine + "\nRequested by: @" + login + "\nRequest ID: " + requestID +
    //          "\nReason:\n" + each reason line prefixed "> "
```

**C5 — `internal/policy`** (stdlib only — the pure core)
```go
type Outcome string // OutcomeApproved "APPROVED" | OutcomeDenied "DENIED" | OutcomeError "ERROR"

type Code string
const (
    CodeNotInstalled    Code = "NOT_INSTALLED"
    CodeNoWriteAccess   Code = "NO_WRITE_ACCESS"
    CodePRNotOpen       Code = "PR_NOT_OPEN"
    CodeNotAuthor       Code = "NOT_AUTHOR"
    CodeAlreadyApproved Code = "ALREADY_APPROVED"
    CodeCooldown        Code = "COOLDOWN"
    CodeRateLimited     Code = "RATE_LIMITED"
    CodeInvalidRequest  Code = "INVALID_REQUEST" // A-11
    CodeError           Code = "ERROR"
    CodeApproved        Code = "APPROVED"        // A-39
)

type Permission int // PermissionNone | PermissionRead | PermissionTriage | PermissionWrite | PermissionMaintain | PermissionAdmin (A-4)
func ParsePermission(raw string) (Permission, bool) // case-insensitive GitHub enum; ok=false on unknown
func AllowsWrite(p Permission) bool                 // write | maintain | admin (A-7)

type User struct { Login string; ID int64 }
type PR struct { Number int; Title, State, HeadSHA string; Draft bool; Author User }
type Installation struct { ID int64; Installed bool }
type PermissionCheck struct { Level Permission; Found bool }
type PriorState string // PriorNone | PriorCurrent | PriorStale
type Prior struct { State PriorState }
type Cooldowns struct { UserOK, RepoOK bool; RetryAfter time.Duration }
type Review struct { CommitID, Body, AuthorLogin, AuthorType string } // decision-input shape (C8 maps from githubapp.Review)

type Input struct {
    User User            // always set (verified, REQ-7)
    RequireAuthor bool   // from config
    AllowDrafts   bool   // from config
    Installation  *Installation   // nil = not yet checked (A-37)
    PR            *PR
    Permission    *PermissionCheck
    Prior         *Prior
    Cooldowns     *Cooldowns
}

type Decision struct {
    Outcome    Outcome
    Code       Code
    Complete   bool // A-37: true iff every lifecycle slot was present when the walk finished
    RetryAfter time.Duration
    ShortSHA   string
    Permission *PermissionCheck
    Prior      *Prior
}

// Decide evaluates lifecycle steps in fixed order — installation → PR state → author (if
// RequireAuthor) → permission → prior → cooldowns — considering only non-nil slots, and
// returns the first failing step. The caller (C8) invokes Decide after each fact is fetched:
// Outcome != Approved ⇒ stop (render + audit); Outcome == Approved && !Complete ⇒ fetch the
// next fact and call again; Outcome == Approved && Complete ⇒ proceed to approve. (A-37)
func Decide(in Input) Decision

// ClassifyPrior is the idempotency filter (REQ-29, A-5): a review "is App" when
// (AuthorType == "Bot" && AuthorLogin == appSlug+"[bot]") OR strings.EqualFold(first line of Body, marker).
// Any App review with CommitID == headSHA ⇒ PriorCurrent; else any App review ⇒ PriorStale; else PriorNone.
func ClassifyPrior(reviews []Review, appSlug, marker, headSHA string) Prior
```

**C6 — `internal/audit`** (imports `policy`)
```go
type PermissionEvidence struct {
    WriteFound bool   `json:"write_found"` // A-9
    Level      string `json:"level"`       // requester's own level, lowercase; "" when not found
}
type ErrorDetail struct {
    GitHubStatus    *int    `json:"github_status,omitempty"`
    GitHubRequestID string  `json:"github_request_id,omitempty"`
    RetryAfter      *int    `json:"retry_after,omitempty"` // seconds
    Detail          string  `json:"detail,omitempty"`      // "timeout" | "commit_moved" | "permission_lookup_truncated" | "api_error"
}
type Event struct {
    RequestID         string             // 32 hex (A-20) — always present
    RequesterLogin    string             // always present
    RequesterID       int64              // always present
    Repo              string             // "owner/repo" lowercase (A-43); omitted if undetermined
    PRNumber          *int               // omitted if undetermined
    PRURL             string             // canonical (A-43); omitted if undetermined
    PRHeadSHA         string             // 40 hex; omitted if undetermined
    PRTitle           string             // omitted if undetermined
    Reason            string             // verbatim (REQ-20); omitted if the field was absent
    InstallationFound *bool              // omitted until step 3
    InstallationID    *int64             // omitted when InstallationFound == false
    PermissionEvidence *PermissionEvidence // omitted until step 6
    PriorApproval     *string            // "none" | "current" | "stale" (A-10); omitted until step 7
    Outcome           string             // "APPROVED" | "DENIED" | "ERROR" — always
    Code              policy.Code        // always (A-39: "APPROVED" on success)
    ErrorDetail       *ErrorDetail       // present iff Outcome == "ERROR"
    ReviewURL         string             // present iff Outcome == "APPROVED"
    ReceivedAt        time.Time          // always (RFC 3339 UTC)
    DecidedAt         time.Time          // always
    GitHubCompletedAt *time.Time         // set when the step-9 call returns (any result); omitted otherwise
}

func NewEmitter(l *slog.Logger) *Emitter
func (e *Emitter) Emit(ev Event)
    // ONE synchronous l.Info("break_glass", ...) with the exact snake_case A-19 attribute names;
    // nil pointer / zero time ⇒ attribute omitted (A-39/A-40), never null/zero.
```

**C7 — `internal/ratelimit`** (imports only `golang.org/x/time/rate`)
```go
type Limiter struct { /* mutex-guarded maps; x/time/rate token buckets */ }

func New(userPerHour, repoPerHour int) *Limiter
    // user/repo windows: rate.Limit(float64(N)/3600), burst N (A-13); HTTP: rate.Limit(1/6.0), burst 5 (A-15)
func (l *Limiter) Start(ctx context.Context) // background sweep: evict entries idle > 2 h every 15 min (A-38)

func (l *Limiter) CheckUser(userID int64) (ok bool, retryAfter time.Duration) // non-consuming (A-38)
func (l *Limiter) CheckRepo(repo string) (ok bool, retryAfter time.Duration) // repo = lowercased "owner/repo" (A-13/A-43)
func (l *Limiter) ConsumeUser(userID int64) bool // false ⇒ caller treats as COOLDOWN (concurrent take)
func (l *Limiter) ConsumeRepo(repo string) bool
func (l *Limiter) HTTPCheck(userID int64) (ok bool, retryAfter time.Duration) // A-15
```

**C8 — `internal/web`**
```go
type Server struct { /* cfg, session key, *githubapp.Client, *ratelimit.Limiter, *audit.Emitter, *prometheus.Registry, templates, shuttingDown func() bool */ }

func New(cfg config.Config, gh *githubapp.Client, rl *ratelimit.Limiter, au *audit.Emitter,
    reg *prometheus.Registry, shuttingDown func() bool) http.Handler
    // routes exactly as the HTTP table (Go 1.22 method+path patterns)

func ParsePRURL(raw string, webHost string) (ref PRRef, err error)
    // pure (REQ-52 table target): https scheme; host == webHost (case-insensitive, A-16/A-43);
    // path /{owner}/{repo}/pull/{n} with the C3-adjacent regexes above; returns canonical ref (A-43)
```
The `POST /requests` handler follows the lifecycle table exactly; its mapping helpers (githubapp → policy types, `Decision` → template data, `APIError` → `ErrorDetail`) are unexported.

### Audit event — JSON examples (for exact-value test assertions, REQ-53)

`slog` adds `time` and `level` to every line (REQ-18: `request_id` is an attribute on every line, including non-audit lines). Tests assert field-by-field on the named fields; the `time`/`level` wrapper is tolerated (A-39).

APPROVED (all fields):
```json
{"time":"2026-12-10T12:00:01.5Z","level":"INFO","msg":"break_glass","request_id":"3f2a9c1b8e4d0a5f6c7b8e9d0a1b2c3d","requester_login":"alice","requester_id":1001,"repo":"acme/payments","pr_number":42,"pr_url":"https://github.com/acme/payments/pull/42","pr_head_sha":"9d0e1f2a3b4c5d6e7f8091a2b3c4d5e6f7a8b9c0","pr_title":"Fix charge rollback","reason":"Incident INC-123: rolling back a bad deploy","installation_found":true,"installation_id":9001,"permission_evidence":{"write_found":true,"level":"write"},"prior_approval":"none","outcome":"APPROVED","code":"APPROVED","review_url":"https://github.com/acme/payments/pull/42#pullreview-77","received_at":"2026-12-10T12:00:00Z","decided_at":"2026-12-10T12:00:01.2Z","github_completed_at":"2026-12-10T12:00:01.5Z"}
```

`NO_WRITE_ACCESS` (PR-derived fields present; evidence shows the requester's own lower level — REQ-15):
```json
{"time":"2026-12-10T12:00:00.9Z","level":"INFO","msg":"break_glass","request_id":"aa11bb22cc33dd44ee55ff6677889900","requester_login":"bob","requester_id":1002,"repo":"acme/payments","pr_number":42,"pr_url":"https://github.com/acme/payments/pull/42","pr_head_sha":"9d0e1f2a3b4c5d6e7f8091a2b3c4d5e6f7a8b9c0","pr_title":"Fix charge rollback","reason":"Incident INC-123: rolling back a bad deploy","installation_found":true,"installation_id":9001,"permission_evidence":{"write_found":false,"level":"read"},"outcome":"DENIED","code":"NO_WRITE_ACCESS","received_at":"2026-12-10T12:00:00Z","decided_at":"2026-12-10T12:00:00.9Z"}
```

`ERROR` (GitHub 429 during approve; `github_completed_at` set because step 9 returned):
```json
{"time":"2026-12-10T12:00:06.1Z","level":"INFO","msg":"break_glass","request_id":"0f1e2d3c4b5a69788796a5b4c3d2e1f0","requester_login":"alice","requester_id":1001,"repo":"acme/payments","pr_number":42,"pr_url":"https://github.com/acme/payments/pull/42","pr_head_sha":"9d0e1f2a3b4c5d6e7f8091a2b3c4d5e6f7a8b9c0","pr_title":"Fix charge rollback","reason":"Incident INC-123: rolling back a bad deploy","installation_found":true,"installation_id":9001,"permission_evidence":{"write_found":true,"level":"write"},"prior_approval":"none","outcome":"ERROR","code":"ERROR","error_detail":{"github_status":429,"github_request_id":"ABCDEF-...","retry_after":45,"detail":"api_error"},"received_at":"2026-12-10T12:00:00Z","decided_at":"2026-12-10T12:00:06.1Z","github_completed_at":"2026-12-10T12:00:06.1Z"}
```

### Review body (exact, REQ-6, A-14)

```
🚨 break-glass approval via autopen
Requested by: @alice
Request ID: 3f2a9c1b8e4d0a5f6c7b8e9d0a1b2c3d
Reason:
> Incident INC-123:
> rolling back a bad deploy
```
Line 1 is the stable marker (`ReviewMarkerLine`) used by the idempotency fallback (A-5). `@`-mentions inside the reason will notify on GitHub — accepted (A-14).

### User-facing messages (pinned by this doc; C8 templates, A-52 — tests assert verbatim)

| Code / case | Message |
|---|---|
| `NOT_INSTALLED` | `autopen is not installed on {repo}. A repository admin can install the autopen GitHub App to enable break-glass approvals.` |
| `NO_WRITE_ACCESS` | `write access not found for @{login}.` + when the query returned a non-none level: ` (found: {level})` — never anything about other users (REQ-10, A-9) |
| `PR_NOT_OPEN` | `PR #{n} is not open.` (also used for a non-existent PR number — A-49: no existence leakage) |
| `NOT_AUTHOR` | `Only the PR author can break glass for this PR (author-only mode is enabled).` |
| `ALREADY_APPROVED` | `autopen already approved this PR on the current commit {short_sha}.` (friendly; A-10) |
| `COOLDOWN` | `Too many break-glass requests in the last hour (per-user or per-repository limit). Retry after {n} s.` |
| `RATE_LIMITED` | `You are submitting requests too quickly. Retry after {n} s.` |
| `INVALID_REQUEST` (URL) | `The PR URL must look like https://{webHost}/{owner}/{repo}/pull/{n} on the configured GitHub host.` |
| `INVALID_REQUEST` (reason) | `Reason must be between 10 and 5000 characters.` |
| `ERROR` (403/429 with retry-after) | `GitHub rate-limited the request. Please retry in {n} s.` |
| `ERROR` (timeout, A-18) | `The GitHub request timed out. Please retry.` |
| `ERROR` (head moved, A-17) | `The PR changed after we checked it. Please submit the request again.` |
| `ERROR` (other) | `The GitHub request failed (HTTP {status}). Please retry or contact a maintainer.` |
| success | `Approved. View the review on GitHub: {review_url}` + stale hint when `prior == stale`: `Note: an earlier autopen approval was on an older commit; this approval applies to the current head.` + static code-owner caveat (REQ-8, A-22): `If the target branch requires code-owner approval, the autopen App's approval may not make the PR mergeable — the App is not a code owner.` |
| login cancelled (REQ-38) | `Sign-in was cancelled. You can try again.` |
| session-expired notice (REQ-38) | `Your GitHub session expired. Please sign in again.` |

The result page also displays: the machine-readable code, the request ID (`X-Request-Id` value), the PR link (when known), and `Retry-After` (when any).

### GitHub failure → outcome mapping (C8, REQ-33)

| Failure | Where | Outcome | `error_detail` |
|---|---|---|---|
| GraphQL/REST transport error or 5xx (any step 3–9) | steps 3–8 | `ERROR` | `{detail: "api_error", github_status, github_request_id}` |
| 403/429 with `Retry-After` (GitHub secondary limits, R4) | any | `ERROR` | `{github_status, retry_after, detail: "api_error"}` |
| 401 from `VerifyUser` | step 1 | no audit (A-11) — clear cookie, 302 `/?notice=session_expired` | — |
| `ErrTokenInvalid`/401 from an installation-token call | steps 3–9 | refresh token once, retry once; still 401 → `ERROR` | `{detail: "api_error", github_status: 401}` |
| 404 from `FetchPR` | step 4 | `PR_NOT_OPEN` (denial, not error — A-49) | — |
| `ErrLookupTruncated` (A-12) | step 6 | `ERROR` | `{detail: "permission_lookup_truncated"}` |
| 404/422 from `Approve` (head moved between check and approve, A-17) | step 9 | `ERROR` | `{detail: "commit_moved"}` |
| context deadline (25 s, A-18) | any GitHub call | `ERROR` | `{detail: "timeout"}` |

### Metrics (pinned, A-46; REQ-45; dedicated `prometheus.Registry`)

| Metric | Type | Labels | Notes |
|---|---|---|---|
| `autopen_requests_total` | counter | `method`, `route`, `status` | request rate; `route` ∈ `{/, /login/callback, /requests, /logout, /healthz, /readyz, /metrics, /static, other}` |
| `autopen_outcomes_total` | counter | `code` | one increment per audited request; `code` = the `Code` enum (incl. `APPROVED`) |
| `autopen_request_duration_seconds` | histogram | `route` | buckets `0.25 0.5 1 2.5 5 10 15 20 30` (covers KPI 1's 30 s) |

This is infra self-monitoring only — no alerting, no break-glass dashboards (OOS-4, OOS-16, OOS-21).


---

## Key Dependencies

| Dependency | Status | Used by | Justification (one line) | Scope flag |
|---|---|---|---|---|
| Go 1.27 stdlib (`net/http`, `html/template`, `log/slog`, `crypto/aes`+GCM, `embed`, `encoding/*`) | existing (AGENTS.md, REQ-21) | all | the mandated stack: routing, SSR UI, JSON logging, session crypto, embedded assets | none |
| `google/go-github` | existing (AGENTS.md) | C4 | PRD-mandated REST client for the GitHub API | none — version = latest stable at scaffold, pinned in `go.mod` (A-36) |
| `shurcooL/githubv4` | existing (AGENTS.md) | C4 | PRD-mandated GraphQL client (installation, collaborator queries) | none — same version policy (A-36) |
| `golang.org/x/time/rate` | existing (PRD REQ-30) | C7 | PRD names the library for the cooldown token buckets + the HTTP-level limiter | **constraint (pinned, A-38):** the pinned version must expose `rate.Limiter.Tokens()` for the non-consuming check; if the chosen release lacks it, C7 implements the same bucket semantics on the same library's exported API only after recording the delta in the scaffold card — do not swap libraries silently |
| `prometheus/client_golang` | **new** (audit A-23, accepted) | C8 | REQ-45 `/metrics` on the same listener; the only dependency beyond AGENTS.md | **flagged:** accepted by the audit; the sole addition to the AGENTS.md dependency list — C0 must record it in `go.mod` and C11's README must mention it |
| `golangci-lint` (tool, not a module dependency) | tooling | C0 (config), C12 (runs it) | AGENTS.md mandates `golangci-lint run` as a gate | **flagged:** not installed on the planning host (audit §4) and no config exists — C0 ships `.golangci.yml`; C12 pins the binary version in the workflow; verify runner availability (A-30) |
| Forgejo Actions (CI platform) | environment | C12 | repo is hosted on Forgejo (A-30) | **flagged:** runner availability unverified — C12 verifies before treating CI as a gate |
| Docker + kubectl | environment | C10 (build/apply locally) | host tooling for image build and manifest check | none — no image publishing (OOS-22) |

**Explicitly NOT needed (anti-scope list):** no database driver or ORM (OOS-3); no web/JS framework (REQ-21); no OpenTelemetry or tracing SDK (OOS-21); no message queue or webhook SDK (OOS-12); no Helm/Kustomize tooling in-repo (plain YAML, OOS-21); no i18n libraries (OOS-23). Anything a card proposes adding beyond the table above is a scope change requiring a docs change first.

---

## File Ownership Map

Single-writer rule: **each file has exactly one owning component; no other component's card may create or modify it.** Directory-level notes are convenience only — the per-file table governs. Frozen files (no owner; any change is a scope/docs change outside MVP) are listed last. Hotspots (audit §5) are marked.

| File | Owner | Notes |
|---|---|---|
| `go.mod` | C0 | module `forgejo.tailf3731.ts.net/gigawhat/autopen`, `go 1.27`, versions per A-36 |
| `go.sum` | C0 | lockfile |
| `.gitignore` | C0 | Go build artifacts, local binaries |
| `.golangci.yml` | C0 | enables the AGENTS.md lint gate |
| `Makefile` | C0 | optional convenience wrapper (A-48) |
| `cmd/autopen/main.go` | C9 | wiring + graceful shutdown (REQ-46) |
| `internal/config/config.go` | C2 | **HOTSPOT (audit §5):** the entire 13-var env contract; only C2 may add/change vars |
| `internal/config/config_test.go` | C2 | validation tables (REQ-52) |
| `internal/session/session.go` | C3 | envelope, cookie, CSRF |
| `internal/session/state.go` | C3 | OAuth state cookie (A-21) |
| `internal/session/session_test.go` | C3 | |
| `internal/session/state_test.go` | C3 | |
| `internal/githubapp/client.go` | C4 | constructor, `AppJWT`, `APIError`, sentinels |
| `internal/githubapp/oauth.go` | C4 | `ExchangeCode`, `VerifyUser` + 60 s cache |
| `internal/githubapp/install.go` | C4 | `InstallationToken` (1 h cache), `InstallationID` (A-3) |
| `internal/githubapp/pr.go` | C4 | `FetchPR` |
| `internal/githubapp/permission.go` | C4 | `CheckWriteAccess` (A-4/A-12) |
| `internal/githubapp/reviews.go` | C4 | `ListAppReviews`, `Approve`, `BuildReviewBody`, marker |
| `internal/githubapp/app.go` | C4 | `AppSlug` (A-44) |
| `internal/githubapp/*_test.go` (unit) | C4 | |
| `internal/policy/types.go` | C5 | **HOTSPOT (audit §5):** `Code` enum — only C5 may add/change codes |
| `internal/policy/policy.go` | C5 | `Decide` (A-37), `ClassifyPrior` |
| `internal/policy/permission.go` | C5 | `ParsePermission`, `AllowsWrite` (A-7) |
| `internal/policy/policy_test.go` | C5 | exhaustive tables (REQ-52) |
| `internal/policy/permission_test.go` | C5 | |
| `internal/audit/event.go` | C6 | `Event`, `PermissionEvidence`, `ErrorDetail` (A-19) |
| `internal/audit/emitter.go` | C6 | `Emit` (REQ-19) |
| `internal/audit/audit_test.go` | C6 | |
| `internal/ratelimit/limiter.go` | C7 | windows + HTTP limiter + eviction (A-13/A-15/A-38) |
| `internal/ratelimit/limiter_test.go` | C7 | |
| `internal/web/server.go` | C8 | route table |
| `internal/web/middleware.go` | C8 | request-id → headers (A-33) → metrics (A-46) |
| `internal/web/home.go` | C8 | `GET /` |
| `internal/web/oauth.go` | C8 | `GET /login/callback` (REQ-38) |
| `internal/web/requests.go` | C8 | `POST /requests` lifecycle (REQ-32) |
| `internal/web/parse.go` | C8 | `ParsePRURL` + reason validation (REQ-3) |
| `internal/web/pages.go` | C8 | render + pinned messages (A-52) |
| `internal/web/metrics.go` | C8 | `prometheus.Registry` + metrics (A-46) |
| `internal/web/embed.go` | C8 | `//go:embed templates static` (A-33) |
| `internal/web/templates/base.tmpl` | C8 | |
| `internal/web/templates/form.tmpl` | C8 | |
| `internal/web/templates/result.tmpl` | C8 | denial/error results |
| `internal/web/templates/success.tmpl` | C8 | incl. code-owner caveat (REQ-8) |
| `internal/web/templates/notice.tmpl` | C8 | login-cancelled / session-expired pages (REQ-38) |
| `internal/web/static/style.css` | C8 | embedded (A-33) |
| `internal/web/parse_test.go` | C8 | URL parser tables (REQ-52) |
| `internal/web/home_test.go` | C8 | unit |
| `internal/web/oauth_test.go` | C8 | unit |
| `internal/web/web_test.go` | **C13** | httptest full-flow integration, every code, security regression (REQ-53, A-32, A-51) |
| `internal/web/fakes_test.go` | **C13** | TLS fake GitHub (REST+GraphQL+OAuth); consumes `test/fixtures/` read-only |
| `Dockerfile` | C10 | A-29 |
| `deploy/k8s/namespace.yaml` | C10 | A-27 placeholder |
| `deploy/k8s/configmap.yaml` | C10 | the 10 non-secret vars (REQ-43) |
| `deploy/k8s/secret.yaml` | C10 | 3 secrets (REQ-41); placeholders only, never real keys |
| `deploy/k8s/deployment.yaml` | C10 | replicas 1, probes, resources, non-root, 30 s grace (REQ-44/48, A-27) |
| `deploy/k8s/service.yaml` | C10 | ClusterIP 80→8080 |
| `deploy/k8s/ingress.yaml` | C10 | TLS; only `/` exposed (A-47) |
| `deploy/k8s/pdb.yaml` | C10 | `maxUnavailable: 1` (A-28) |
| `.forgejo/workflows/ci.yml` | C12 | A-30 + gated E2E |
| `README.md` | C11 | replaces stub (REQ-50) |
| `docs/runbook.md` | C11 | REQ-51 |
| `docs/notes/architecture-and-contracts.md` | C11 | this file (planning reference after merge) |
| `docs/notes/spike-github-api.md` | **C1** | REQ-55 findings |
| `test/fixtures/*.json` | **C1** | captured GitHub responses; read-only for C13 |
| `e2e/e2e_test.go` | **C13** | gated E2E (REQ-54, A-31) |

**Frozen (no owner — any change is out of MVP scope):** `LICENSE`, `AGENTS.md` (the A-35 pointer fix is a later docs change), `docs/PRD.md`, `docs/notes/mvp-scope-audit.md`.

**New top-level directories introduced (A-45):** `test/` (fixtures) and `e2e/` (gated E2E) — both test-only; the PRD component layout (REQ-23) for the application itself is unchanged.

**Collision guidance for parallel cards** (audit §5 hotspots, made concrete):
1. The env-var list lives only in `internal/config/config.go` (C2). A card that "needs a new var" must change C2's contract in the plan first — never patch the file from another card.
2. The `Code` enum lives only in `internal/policy/types.go` (C5); C6/C8/C13 consume it.
3. `internal/web` files split cleanly: C8 owns everything in that directory **except** `web_test.go`/`fakes_test.go` (C13). The two never edit the same file.
4. `test/fixtures/` is written by C1 and read by C13 — C13 cards must not alter fixture content (a content change means the spike found something new → re-run C1's delta).
5. `docs/` files: C11 owns README/runbook; C1 owns the spike note; the audit + PRD + this file are frozen.

---

## Scope Guard

OOS-1..OOS-25 (audit §2) remain out of scope for the MVP. Cross-check against the contracts above: **no component, file, signature, route, dependency, or assumption in this doc implements any item below.** If a later card's plan introduces one of these, it is a scope change requiring a docs change first.

| ID | Out of scope (audit §2) | Where this doc keeps it out |
|---|---|---|
| OOS-1 | Merging PRs — approve only | C4 `Approve` is the only write action; no merge call anywhere |
| OOS-2 | Human-in-the-loop approval | fully automated pipeline (REQ-32) |
| OOS-3 | Any database / persistent store | Data Model: no persistence; no DB dependency (anti-scope list) |
| OOS-4 | Alerting (Slack/PagerDuty/webhooks out) | no alerting component or dependency |
| OOS-5 | `/history` page | no such route in the HTTP table |
| OOS-6 | Branch-protection / repo-settings management, incl. detecting code-owner requirements | static caveat only (A-22); no protection API calls |
| OOS-7 | Non-GitHub hosts | single GitHub integration (C4); `GITHUB_API_BASE` covers GHES only (A-16) |
| OOS-8 | Approval revocation / auto-expiry | no revocation call; staleness handled re-approval (REQ-11) |
| OOS-9 | Slack / mobile UI | single SSR web UI |
| OOS-10 | Repo allowlist | all installed repos in scope (REQ-12) |
| OOS-11 | AI/LLM components | none (PRD §3) |
| OOS-12 | `pull_request` webhooks / lifecycle tracking | no webhook route or SDK |
| OOS-13 | Shared-store rate limiter / multi-replica / HPA | in-memory limiter, `replicas: 1` |
| OOS-14 | Abuse controls beyond public review body + audit | accepted risk R3, documented in runbook |
| OOS-15 | GHES hardening beyond `GITHUB_API_BASE` + host derivation | A-16 is the whole of GHES support |
| OOS-16 | Security dashboard / queryable audit store / SSO federation / multi-App | audit = stdout events only |
| OOS-17 | Cross-request locking / dedup | R10 accepted; step 7 is the only idempotency control |
| OOS-18 | In-service tamper evidence (signing, hash chains) | pipeline property (REQ-16) |
| OOS-19 | User-token refresh | 8 h session; 401 → re-login (REQ-38, A-26) |
| OOS-20 | JSON/REST API or CLI | form flow only; no API routes in the HTTP table |
| OOS-21 | Helm, NetworkPolicy, ServiceMonitor, in-app HSTS, OTel | plain YAML; headers per A-33 only; no tracing SDK |
| OOS-22 | Image publishing / CD / release automation | CI = build+test only (C12) |
| OOS-23 | i18n, theming, admin UI, config hot-reload, multi-PR batch | single-language single-form UI; config is startup-only |
| OOS-24 | Live GitHub calls from `/readyz` | A-23: readyz = config + key + shutdown flag only |
| OOS-25 | Automating GitHub's interactive login UI in E2E | A-31: token-minted session, no UI automation |

---

## New Assumptions (A-37 .. A-52)

The audit's A-1..A-36 are **adopted unchanged** wherever referenced above (owner acks still pending per audit §3.1: A-1 new env vars, A-2 premise result, A-11 new denial code — collecting them does not block the non-spike work). The following are **new assumptions introduced by this doc**, continuing the audit's numbering. Each is minimal, reversible via a docs change, and flagged so downstream cards treat it as contract.

| ID | Decision (pinned by this doc) | Rationale |
|---|---|---|
| A-37 | `policy.Decide` evaluates lifecycle steps in fixed order over **non-nil slots only** and returns the first failure; `Decision.Complete` reports whether all slots were present; C8 calls it after each fetched fact and proceeds iff `Approved` (and `Complete` for the final call) | REQ-32's exact check order forces short-circuiting *before* expensive GitHub calls; a single pure function with presence semantics keeps policy I/O-free (REQ-24) and fully table-testable (REQ-52) |
| A-38 | Cooldown windows are `x/time/rate` token buckets (rate N/h, burst N); the non-consuming check uses `Limiter.Tokens()`; entries idle > 2 h are evicted by a 15-min sweep | A-13 mandates "check both before consuming either" + consumption only at step 9; `Tokens()` is the only non-consuming peek; eviction bounds memory growth the PRD leaves unaddressed (R5 makes state non-correctness-bearing) |
| A-39 | Audit `Emit` is one synchronous `slog.Info("break_glass", …)` with exact A-19 attribute names; `code: "APPROVED"` on success; nil/zero fields omitted (never null/zero); integration tests assert field-by-field (tolerating slog's `time`/`level` wrapper) | REQ-14/19 + A-19/A-20; byte-exact JSON assertion would be brittle against slog's time formatting |
| A-40 | HTTP status map: no-session 302; CSRF 403 (no audit); `INVALID_REQUEST` 400 (form re-render); `RATE_LIMITED` 429 + `Retry-After`; all policy denials and `ERROR` → 200 result page; success 200 | business outcomes are not transport errors; A-11's semantics (403 no audit, form re-render) need a fixed status |
| A-41 | The "result page" of REQ-35 is **rendered in the `POST /requests` response**; there is no `GET /result` route | stateless + OOS-3: no store to look results up by ID; a URL-carried decision would leak outcomes to referrers and history |
| A-42 | Cookie names: `autopen_session` (8 h) and `autopen_oauth_state` (10 min), both `Path=/`, `HttpOnly`, `Secure`, `SameSite=Lax` | REQ-36/A-21 fix flags+TTLs; names were unspecified |
| A-43 | Canonical PR URL: lowercase owner, no userinfo/port, `https://{webHost}/{owner}/{repo}/pull/{n}`; used for GitHub calls, audit `pr_url`, and the repo rate key | one normalized identity for calls, logs, and keys; avoids case/percent-encoding drift |
| A-44 | The App slug is fetched once via `GET /app` (App JWT) and cached in-process; used by `ClassifyPrior` identity matching | A-5 needs the slug to build `slug[bot]`; one cheap startup/first-use call |
| A-45 | New top-level dirs `test/` (fixtures) and `e2e/` (gated E2E), both test-only | the PRD component layout (REQ-23) covers app packages; its test strategy (REQ-53/54) needs a home outside `internal/` |
| A-46 | Metrics: `autopen_requests_total{method,route,status}`, `autopen_outcomes_total{code}`, `autopen_request_duration_seconds{route}` (buckets 0.25…30) on a dedicated registry | REQ-45's three signals made concrete for dashboards; buckets span KPI 1 |
| A-47 | k8s = 7 plain-YAML files under `deploy/k8s/`; every cluster-specific value is a `__UPPER_SNAKE_PLACEHOLDER__` documented in the runbook; Ingress exposes only `/` | A-27's placeholder convention made precise; A-23/REQ-45: probes+metrics scraped in-cluster, never public |
| A-48 | `Makefile` is an optional convenience wrapper for AGENTS.md commands — not a REQ target; drop it if it fights the tree | the audit lists it "absent, must be created" but no REQ names it |
| A-49 | `FetchPR` 404 (non-existent PR number) is reported as `PR_NOT_OPEN` | a wrong number is indistinguishable from a closed one to the caller; same message = no PR-existence leakage (mirrors REQ-26's no-leakage intent) |
| A-50 | Spike deliverables: `docs/notes/spike-github-api.md` + `test/fixtures/*.json`; spike code lives in a throwaway module outside the repo | keeps the main module clean (REQ-23) while making fixtures durable for C13 |
| A-51 | Integration tests run the full real stack with `GITHUBAPIBASE` pointed at a TLS `httptest` fake GitHub (REST + GraphQL + OAuth endpoints) — the A-16 configurable base URL is the test seam; **no client interface is introduced** | REQ-53 asks for httptest fakes *of the GitHub APIs*; the base URL already makes this possible without adding a layer the PRD doesn't require |
| A-52 | The user-facing message strings in `Interfaces / APIs` are pinned verbatim; changing one is a docs change + a C13 test change | REQ-53 asserts messages per code; A-9/A-10 fix their semantics, exact wording was open |

---

## SOURCES

- `docs/notes/mvp-scope-audit.md` (this branch, 00844c8): the 55 REQ, 25 OOS, A-1..A-36, repo inventory, critical-path and hotspot analysis — all `A-n` (n ≤ 36) references and the OOS table are quoted from it.
- `docs/PRD.md` (f4ab809, Draft v2, 223 lines, read in full): source of the component layout, request lifecycle, integration points, security, deployment, config, test strategy, risks, and decisions.
- `AGENTS.md` (f4ab809): module path, package layout, build/test/lint commands, conventional-commits and license-header conventions.
- `README.md` (f4ab809): the 2-line stub to be replaced (REQ-50).
- `LICENSE` (f4ab809): Apache-2.0.
- Host checks from audit §4 (2026-12-10): `go1.27.4` present, `golangci-lint` not installed, `docker`/`kubectl` present; `git log` at `f4ab809`/`00844c8` confirming the pre-scaffold tree and the `feat/mvp` branch base.
