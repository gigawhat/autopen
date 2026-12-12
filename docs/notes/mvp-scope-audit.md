# MVP Scope Audit — autopen v0.1

- **Kanban:** t_7d662bfd (planning pass for parent t_73ba974f). No application code was written.
- **Date:** 2026-12-10
- **Inputs audited:** `docs/PRD.md` (Draft v2, commit `f4ab809`, 223 lines, read in full), `AGENTS.md`, `README.md`, `LICENSE`, full repository tree.
- **How to use:** IDs are stable. Downstream cards cite `REQ-n` (requirements), `OOS-n` (out of scope) and `A-n` (ambiguities + assumed defaults). Where a default below conflicts with the PRD, the PRD wins unless the PRD owner acks the change.

---

## 0. TL;DR

1. The repo is **pre-scaffold**: 4 files (`LICENSE`, `README.md` stub, `AGENTS.md`, `docs/PRD.md`). No `go.mod`, no source, no tests, no CI, no Dockerfile, no manifests, no `.gitignore`.
2. The PRD defines **55 MVP requirements** (REQ-1..REQ-55), all traced to a PRD section below.
3. **5 BLOCKING ambiguities** (A-1..A-5). All five sit in GitHub integration and are resolved by the implementation spike the PRD already mandates (§5 MVP). So **the spike is on the critical path** ahead of `internal/githubapp`, the httptest fakes and E2E. Scaffold, config, session crypto, policy, audit, rate limiting, templates, Dockerfile, manifests and docs do **not** depend on the spike and can run in parallel.
4. **Decide these once, before fan-out** (the planner/orchestrator owns them, not workers): A-1 (OAuth env vars), A-11 (`INVALID_REQUEST` code), A-14 (review body / marker text), A-16 (web-host derivation), A-19 (audit event schema).

---

## 1. MVP Requirements (traceable)

Section tags: `§1` Executive Summary · `§2/S1..S4` user stories · `§2/NG` Non-Goals · `§4/Arch` Architecture Overview · `§4/Comp` component layout · `§4/Int` Integration Points · `§4/LC` Request Lifecycle · `§4/Test` Test Strategy · `§4/Sec` Security & Privacy · `§4/Dep` Deployment · `§4/Cfg` Configuration · `§5/MVP` Phased Rollout MVP · `§5/R#` Technical Risks · `§5/D#` Decisions · `§1/KPI#` success criteria.

### 1.1 Product behavior

| ID | Requirement | Source |
|---|---|---|
| REQ-1 | Stateless single Go binary with a web UI, deployed as a single k8s Deployment. | §1, §4/Arch, §5/D3 |
| REQ-2 | Users sign in through a **new standalone GitHub App** using user-to-server OAuth. The user token is for identity only (`read:user` intent). All repo actions use the App installation token, never the user's credentials. | §1, §4/Int, §4/Sec, §5/D4 |
| REQ-3 | The submit form takes a well-formed PR URL `https://github.com/{owner}/{repo}/pull/{n}` on an allowed GitHub domain (default `github.com`) and a reason (required, 10–5000 chars). | §2/S1, §4/LC-2 |
| REQ-4 | **Any** user with at least write access may break glass for a PR, not only its author. `REQUIRE_AUTHOR` (default `false`) restricts this to the PR author; a mismatch is denied `NOT_AUTHOR`. | §2/S1, §4/LC-5, §5/D1 |
| REQ-5 | On submit, the App approves the PR within 30 s. The success screen links to the resulting GitHub review. | §2/S1, §4/LC-9 |
| REQ-6 | The review is attributed to the App. Its body contains the requester handle, the reason, the request ID and a clear `🚨 break-glass` marker. | §2/S1, §4/Int (Approval) |
| REQ-7 | Requester identity is re-verified with the user's OAuth token on every request; the cookie is never trusted alone. `GET /user` result is cached for 60 s. | §2/S1, §4/LC-1 |
| REQ-8 | The success screen warns that a branch-protection **code-owner** requirement may still block the merge (the App is not a code owner). The same caveat goes in the runbook. | §2/S1 |
| REQ-9 | Every denial renders a machine-readable code plus a human message: `NOT_INSTALLED`, `NO_WRITE_ACCESS`, `PR_NOT_OPEN`, `NOT_AUTHOR` (only when `REQUIRE_AUTHOR=true`), `ALREADY_APPROVED`, `COOLDOWN` (with retry-after), `RATE_LIMITED`, `ERROR` (GitHub API failure, with code). | §2/S2 |
| REQ-10 | `NO_WRITE_ACCESS` says write access was **not found** for the requester. It never lists other collaborators or their permission levels. | §2/S2, §2/S3 |
| REQ-11 | `ALREADY_APPROVED` distinguishes current vs stale approvals. A prior App review on the **current** head SHA gives `ALREADY_APPROVED` (friendly, not an error). A prior review on an **older** SHA allows re-approval, with a UI hint. | §2/S2, §4/LC-7, §5/R2 |
| REQ-12 | Only repos where the App is installed are in scope, and all installed repos are in scope (no allowlist). Uninstalled repos are denied `NOT_INSTALLED`. Scope resolution is logged per request. | §2/S4 |
| REQ-13 | Access means collaborator permission on the repo. Org membership alone never counts. | §2/NG |

### 1.2 Audit & privacy

| ID | Requirement | Source |
|---|---|---|
| REQ-14 | Every request (approved, denied or errored) emits **exactly one** structured JSON event to stdout via `slog`. Fields: request ID, requester login + user ID, repo, PR number / URL / head SHA, PR title, reason, permission evidence, outcome (`APPROVED`, `DENIED` or `ERROR`) + code, and timestamps (received, decision, GitHub completion). | §2/S3, §4/LC-10, §1/KPI4 |
| REQ-15 | Permission evidence covers only the requester's own account (write access found or not found). No other collaborator identity or permission appears in any log line. | §2/S3, §4/LC-6 |
| REQ-16 | Events are append-only by construction. No update or delete path exists anywhere in the service. Immutability and retention (≥ 13 months) are log-pipeline properties, documented in the runbook. | §2/S3, §4/Dep |
| REQ-17 | Secrets never appear in any log line, and CI asserts this. | §2/S3, §4/Sec, §4/Test, §5/R6 |
| REQ-18 | Every log line carries `request_id`. `LOG_LEVEL=debug` adds request traces. | §4/Int (Structured logging), §4/Cfg |
| REQ-19 | The audit event is a single event per request, logged synchronously. | §5/R7 |
| REQ-20 | Logs contain only the GitHub login, user ID, repo/PR metadata and the user's own reason text. Source code is never fetched. Reason text is template-escaped on render and stored verbatim in the log. | §4/Sec (Privacy) |

### 1.3 Architecture & GitHub integration

| ID | Requirement | Source |
|---|---|---|
| REQ-21 | Go 1.27+, stdlib `net/http` with Go 1.22+ method+path patterns, server-rendered `html/template`, no JS framework. | §4/Arch |
| REQ-22 | Idempotency and staleness come live from the GitHub API. The only in-memory state is rate limiting. | §4/Arch (see A-25 for the PRD-mandated caches) |
| REQ-23 | Package layout: `cmd/autopen` (entrypoint, wiring, graceful shutdown), `internal/config`, `internal/session`, `internal/githubapp`, `internal/policy`, `internal/audit`, `internal/ratelimit`, `internal/web`, each with the responsibilities listed in the PRD. | §4/Comp, AGENTS.md |
| REQ-24 | `internal/policy` is a pure decision function: inputs (user, PR, permission, prior reviews, window counts) → outcome + code. No I/O. | §4/Comp, §4/Test, AGENTS.md |
| REQ-25 | `internal/githubapp` covers: App JWT, user-token exchange, installation tokens (1 h, cached), REST via `google/go-github`, GraphQL via `shurcooL/githubv4`, and a configurable `GITHUB_API_BASE`. | §4/Comp, §4/Int, §5/R6 |
| REQ-26 | Installation detection uses GraphQL `repository { installation { id } }` with the **App JWT**, not a 404 check. `null` or repo-not-visible gives `NOT_INSTALLED`. Private and public not-installed repos get the same message (no repo-existence leakage). The lookup also yields the installation ID. | §4/Int, §4/LC-3, §5/R8 |
| REQ-27 | The PR must be `OPEN`, else `PR_NOT_OPEN`. Drafts are allowed when `ALLOW_DRAFTS=true` (the default). | §4/LC-4, §4/Cfg |
| REQ-28 | Permission check: GraphQL collaborator roles filtered to WRITE/MAINTAIN, and the requester must be present, else `NO_WRITE_ACCESS`. **Paginated:** loop while `hasNextPage` (100/page), with a bounded maximum. `affiliation` is configurable, default `DIRECT`. Log the permission actually found as evidence. | §4/Int, §4/LC-6, §5/R1 |
| REQ-29 | Idempotency: list the PR's reviews, keep those authored by the App, and compare `commit_id` with the PR `head.sha`. Author matching is defensive: App identity where exposed, plus a body-marker fallback. | §4/Int, §5/R2, §5/R9 |
| REQ-30 | Cooldowns: in-memory rolling windows per user (default 5/h) and per repo (default 20/h). Exceeding either gives `COOLDOWN` with `retry-after`. Uses `golang.org/x/time/rate`. | §4/LC-8, §4/Comp, §5/R4 |
| REQ-31 | Approval: `POST /repos/{o}/{r}/pulls/{n}/reviews` with `event: APPROVE` via the installation token. The body is marker + requester + reason + request ID. | §4/Int, §4/LC-9 |
| REQ-32 | Checks run in **exactly this order**: authn → parse → installation → PR state → author (if enabled) → permission → idempotency → cooldowns → approve → audit. One audit event on every path. | §4/LC |
| REQ-33 | On GitHub 403/429, honor `Retry-After`, audit the request as `ERROR` and show a clean user message. | §5/R4 |
| REQ-34 | Concurrent submissions need no locking. A duplicate App approval on the same commit is acceptable. | §5/R10 |

### 1.4 Web, session & security

| ID | Requirement | Source |
|---|---|---|
| REQ-35 | Routes: `GET /` (redirects unauthenticated users to GitHub; otherwise shows the form), `/login/callback`, `POST /requests`, a result page, `/healthz`, `/readyz`, `/metrics`, `/logout`. | §4/Arch diagram, §4/Comp, §4/Dep |
| REQ-36 | The session cookie is AES-256-GCM-encrypted, `HttpOnly`, `Secure`, `SameSite=Lax`, with an 8 h TTL. | §4/Arch diagram, §4/Sec |
| REQ-37 | CSRF: a per-session token is bound to forms, and the OAuth `state` parameter is validated on callback. | §4/Sec, §4/Int |
| REQ-38 | OAuth edge cases: if the user cancels consent (`?error=access_denied`), show a friendly sign-in-cancelled page and create no session. If the token is later revoked or invalid (401 on `GET /user`), clear the cookie and redirect to login with a notice. | §4/Sec, §5/MVP |
| REQ-39 | HTTP-level rate limit on `POST /requests`, in addition to the cooldowns. | §4/Sec |
| REQ-40 | Least privilege: the App gets only the minimum repository permissions (see A-6) and the user OAuth scope is `read:user`. | §4/Int, §4/Sec |
| REQ-41 | The App private key and `SESSION_KEY` come from a k8s Secret via env injection. They are never logged and never put in URLs. | §4/Sec, §4/Dep |
| REQ-42 | HTTP security headers: CSP, `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`. `/logout` clears the session cookie. | §4/Dep, §5/MVP |
| REQ-43 | Config is read from env and validated at startup. Variables and defaults: `GITHUB_APP_ID` (req), `GITHUB_APP_PRIVATE_KEY` (req), `GITHUB_API_BASE=https://api.github.com`, `SESSION_KEY` (req, 32-byte base64), `REQUIRE_AUTHOR=false`, `PERMISSION_AFFILIATION=direct` (`direct` or `all`), `ALLOW_DRAFTS=true`, `RATE_USER_PER_HOUR=5`, `RATE_REPO_PER_HOUR=20`, `ADDR=:8080`, `LOG_LEVEL=info`. | §4/Cfg, §4/Comp |

### 1.5 Operations & deployment

| ID | Requirement | Source |
|---|---|---|
| REQ-44 | `/healthz` is the liveness probe and `/readyz` the readiness probe. | §4/Dep, §4/Comp |
| REQ-45 | `/metrics` (Prometheus) on the same listener: request rate, outcome-code counters, latency histogram. This is infra self-monitoring, not alerting. | §4/Dep, §5/MVP |
| REQ-46 | Graceful shutdown. | §4/Comp |
| REQ-47 | Dockerfile. | §5/MVP |
| REQ-48 | k8s manifests: Deployment (`replicas: 1`), Service, Ingress + TLS, Secret/ConfigMap, PDB, resource limits, liveness/readiness probes. | §4/Dep, §4/Int (Kubernetes), §5/MVP |
| REQ-49 | Logs flow stdout → node log agent → pipeline. Retention ≥ 13 months is configured on the pipeline and documented. | §4/Dep |

### 1.6 Documentation, tests, CI, spike

| ID | Requirement | Source |
|---|---|---|
| REQ-50 | A real `README.md` replacing the stub. | §5/MVP, AGENTS.md |
| REQ-51 | Runbook covering: GitHub App creation + installation, k8s deployment, the code-owner caveat, pipeline retention ≥ 13 months, immutability, and pipeline HA. AGENTS.md names the path `docs/runbook.md`. | §5/MVP, §2/S1, §2/S3, §4/Dep, §5/R7, AGENTS.md |
| REQ-52 | Unit tests: exhaustive table tests for policy (permission matrix × PR state × author mode × staleness × cooldowns), the PR-URL parser, and config validation. | §4/Test |
| REQ-53 | Integration tests with `httptest` fakes of GitHub REST + GraphQL. Full flow login → submit, asserting the exact approval call and the exact JSON event for **every** outcome code, and no secret material in any emitted line. Security regression tests for the CSRF token, cookie flags, OAuth `state` and no-secrets-in-logs, all run in CI. | §4/Test |
| REQ-54 | CI runs unit + httptest integration tests, plus E2E gated on CI secrets: a disposable GitHub org with the App installed, a throwaway account, and assertions that the review appears and that a non-writer is denied. | §4/Test, §5/MVP |
| REQ-55 | An implementation spike pins the GraphQL `installation` field shape, the App review author identity, the exact App permission matrix and the collaborator-role query shape, all **before** dependent MVP code lands. | §5/MVP, §4/Int, §5/R1, §5/R8, §5/R9 |

**Measurable targets carried by the requirements above** (§1/KPI): definitive outcome ≤ 30 s for 100 % of requests (REQ-5, A-18); p95 submit → approval < 10 s; zero approvals for non-writers (REQ-28, REQ-52); 100 % complete audit events (REQ-14). KPI 3's quarterly review, KPI 4's pipeline delivery > 99.9 %, KPI 5 (median < 5 min end to end) and KPI 6 (99.9 % availability) are measured **outside** the service. The MVP only has to emit the signals (REQ-14, REQ-44, REQ-45).

### 1.7 PRD coverage check

| PRD section | Covered by |
|---|---|
| §1 Problem / Solution / KPIs | REQ-1, -2, -5, -14, -28; KPI note above |
| §2 Personas | Context only, no requirements of their own |
| §2 S1 | REQ-3..REQ-8 |
| §2 S2 | REQ-9..REQ-11 |
| §2 S3 | REQ-14..REQ-17 |
| §2 S4 | REQ-12 |
| §2 Non-Goals | REQ-13 + OOS-1..OOS-11 |
| §3 AI | Not applicable (PRD says so) |
| §4 Architecture / Components | REQ-21..REQ-25, REQ-35 |
| §4 Integration Points | REQ-2, -25, -26, -28, -29, -31, -18, -48 |
| §4 Request Lifecycle 1–10 | REQ-7, -3, -26, -27, -4, -28, -11, -30, -31, -14 (order: REQ-32) |
| §4 Test Strategy | REQ-52..REQ-54 |
| §4 Security & Privacy | REQ-17, -20, -36..-41 |
| §4 Deployment | REQ-41, -42, -44, -45, -48, -49 |
| §4 Configuration | REQ-43 |
| §5 Phased Rollout MVP | REQ-45..REQ-55; v1.1/v2.0 → OOS |
| §5 Risks R1–R10 | R1→REQ-28/A-4/A-8 · R2→REQ-11 · R3→OOS-14 (accepted) · R4→REQ-30/-33 · R5→REQ-48 · R6→REQ-17/-25 · R7→REQ-19/-51 · R8→REQ-26/A-3 · R9→REQ-29/A-5 · R10→REQ-34 |
| §5 Decisions 1–4 | REQ-4, OOS-4, REQ-1/-48, REQ-2 |

---

## 2. Out of Scope (explicit)

Do not build these in the MVP. Items 1–11 are PRD non-goals, 12–17 are PRD roadmap items or accepted risks, and 18+ are things the PRD implies or invites but does not require.

| ID | Out of scope | Basis |
|---|---|---|
| OOS-1 | Merging PRs. The service only approves; the author merges manually. | §2/NG |
| OOS-2 | Human-in-the-loop approval. | §2/NG |
| OOS-3 | Any database or persistent store. | §2/NG |
| OOS-4 | Alerting (Slack, PagerDuty, email, webhooks out). | §2/NG, §5/D2 |
| OOS-5 | A user-facing `/history` page. | §2/NG, §5 v1.1 |
| OOS-6 | Branch-protection or repo-settings management, including **detecting** code-owner requirements (see A-22). | §2/NG |
| OOS-7 | Non-GitHub hosts (Forgejo, GitLab). | §2/NG |
| OOS-8 | Approval revocation or auto-expiry. | §2/NG, §5 v2.0 |
| OOS-9 | Slack or mobile UI. | §2/NG |
| OOS-10 | A repo allowlist. | §2/S4 |
| OOS-11 | AI/LLM components. | §3 |
| OOS-12 | `pull_request` webhooks and lifecycle tracking (the MVP has no webhook endpoint). | §5 v1.1 |
| OOS-13 | Shared-store rate limiter, multi-replica, HPA. | §5 v1.1, §4/Dep |
| OOS-14 | Abuse controls beyond the public review body + audit, such as blocking self-approval of risky PRs. | §5/R3 (accepted risk) |
| OOS-15 | GHES hardening beyond a configurable `GITHUB_API_BASE` and host derivation (A-16). | §5 v1.1 |
| OOS-16 | Security dashboard, queryable audit store, enterprise SSO federation, multi-App tenancy. | §5 v2.0 |
| OOS-17 | Locking or deduplication across concurrent requests. | §5/R10 |
| OOS-18 | Tamper evidence inside the service (signing, hash chains). Tamper evidence and immutability belong to the log pipeline. | §2/S3 |
| OOS-19 | User-token refresh (refresh-token flow). Session lifetime is 8 h; on 401 the user re-logs in. | A-26 |
| OOS-20 | A JSON/REST API or CLI for automation. Only the HTML form flow exists. | §4/Arch (implied) |
| OOS-21 | Helm chart, NetworkPolicy, ServiceMonitor/PodMonitor CRDs, HSTS in-app (Ingress concern), OpenTelemetry tracing. | Not in §4/Dep or §5/MVP |
| OOS-22 | Container image publishing / CD pipeline / release automation. CI builds and tests only. | Not in §5/MVP (see A-29) |
| OOS-23 | i18n, theming, admin UI, config hot-reload, multi-PR batch requests. | Not in PRD |
| OOS-24 | Live GitHub calls from `/readyz` (readiness must not depend on GitHub availability). | A-23 |
| OOS-25 | Automating GitHub's interactive login UI in E2E. | A-31 |

---

## 3. Ambiguities, gaps & recommended assumptions

> Note: this pass ran with no network access, so I could not check GitHub API claims against live docs or the live GraphQL schema. Items that depend on GitHub API behaviour say so. Each one is routed to the spike (REQ-55), which is the PRD's own mechanism for exactly this.

### 3.1 BLOCKING

**A-1 — OAuth user-token flow and config contract. BLOCKING**
- *Question:* Which OAuth endpoints and credentials does login use? The PRD diagram shows `github.com/login/oauth/app/authorize?app_id=…&scope=read:user` with the exchange via `POST /app/user-access-tokens` + App JWT. That does not match GitHub's documented GitHub App user-authorization web flow as I know it: `GET {web}/login/oauth/authorize?client_id=…&state=…`, then `POST {web}/login/oauth/access_token` with `client_id` + `client_secret` + `code`. App user tokens are also governed by App permissions, not OAuth scopes. The §4/Cfg table has no client ID or client secret.
- *Why it blocks:* it fixes the `internal/config` schema, the `internal/session` login handler, the k8s Secret contents and the httptest OAuth fake.
- *Recommended default:* use the documented web flow. Add `GITHUB_CLIENT_ID` (ConfigMap, required) and `GITHUB_CLIENT_SECRET` (k8s Secret, required, never logged, included in the no-secrets assertion). Use the callback URL registered on the App and add **no** public-URL env var. Keep the PRD invariant: the user token is used only for `GET /user`. The spike confirms the endpoints. **Needs PRD-owner ack** for the two new env vars.

**A-2 — Premise: does an App `APPROVE` review satisfy required-review rules? BLOCKING (product premise)**
- *Question:* KPI 5 and S1 assume an App approval makes the PR mergeable under required-approvals branch protection and/or rulesets (the code-owner case is already called out as a caveat). I am not certain this holds for every protection configuration (classic protection vs rulesets, `dismiss stale approvals`, `require approval of most recent push`).
- *Why it blocks:* if it does not hold, the core feature cannot meet its goal. Building the approver before checking this is wasted effort.
- *Recommended default:* add this to the spike scope. On a disposable repo, verify mergeability after an App approval under (a) classic protection with 1 required approval and (b) a ruleset with 1 required approval, and record the results in the spike notes. If either fails, escalate to the PRD owner before `internal/githubapp` approval work starts. Nothing in scaffold, policy, session or audit waits on this.

**A-3 — GraphQL `installation` field shape. BLOCKING (spike-gated)**
- *Question:* What exact query or field returns the installation ID for a repo under the App JWT, and how do null / not-visible look? The PRD says this is to be verified in the spike (R8).
- *Why it blocks:* the `internal/githubapp` installation lookup and its fake.
- *Recommended default:* hide it behind a narrow interface, e.g. `InstallationID(ctx, owner, repo) (id int64, found bool, err error)`, so policy and web are unaffected. The spike captures real response fixtures for the fakes. If the GraphQL field is not available to an App JWT, the spike should evaluate REST `GET /repos/{owner}/{repo}/installation` (App JWT) as the fallback. That endpoint is an installation lookup, not the repo-read 404 that R8 rejects. Not verified live.

**A-4 — Collaborator-permission query shape. BLOCKING (spike-gated)**
- *Question:* The PRD names `repository { collaboratorRoles(affiliation:, permissions: [WRITE, MAINTAIN]) }`. I could not confirm that this field exists. The GraphQL schema I know exposes `repository.collaborators(affiliation:, query:/login:)` with `edges { permission }`. The installation-token permission needed to read collaborators also isn't pinned.
- *Why it blocks:* the `internal/githubapp` permission lookup, its fake, and the exact App permission matrix (A-6).
- *Recommended default:* the spike pins the real query. Prefer a shape that filters to the requester's login (no paging through all collaborators) if the schema supports it; otherwise page 100 per page with the A-12 cap. Policy takes an abstract permission level (`NONE` / `READ` / `TRIAGE` / `WRITE` / `MAINTAIN` / `ADMIN`), so policy work is **not** blocked.

**A-5 — App review author identity (R9). BLOCKING (spike-gated)**
- *Question:* Is the App's review author `slug`, `slug[bot]`, or a Bot-typed actor in REST vs GraphQL?
- *Why it blocks:* the idempotency filter. A wrong match causes duplicate approvals or missed staleness.
- *Recommended default:* match on App identity where the response exposes it (expected: REST review `user.type == Bot` and `user.login == <slug>[bot]`, unverified). Fall back to matching the first line of the review body against the fixed marker (A-14). The spike captures real payloads as fixtures.

### 3.2 NON-BLOCKING (proceed with the default)

| ID | Question / gap | Why it matters | Recommended default (minimal scope) |
|---|---|---|---|
| A-6 | §4/Sec says the App holds only "PR + Contents **read**". §4/Int says **Pull requests: Read & Write**, Contents: Read. | Approval needs PR write; this decides the App registration in the runbook. | **PR: Read & Write**, **Metadata: Read** (always granted), **Contents: Read** only if the spike shows it is needed (source is never fetched, REQ-20). Treat the §4/Sec wording as a typo. |
| A-7 | §4/Int lists `[WRITE, MAINTAIN]`, but the text says "**at least** write". Do repo **admins** pass? | Policy table rows; false denials for admins in an emergency. | `WRITE`, `MAINTAIN` and `ADMIN` all pass. `TRIAGE`, `READ` and `NONE` are denied. The policy table covers all six levels. |
| A-8 | `PERMISSION_AFFILIATION` is in the MVP config table as `direct` or `all`, but R1 and the roadmap call `all` a v1.1 feature. | Config validation + query parameter. | MVP parses and validates both values and passes them to the query (trivial), default `direct`. `all` is documented as supported but not E2E-tested. Team-grant hardening stays v1.1. |
| A-9 | R1 says the denial message states "the effective permission found"; S2/S3 say "write access not found" and requester-only evidence. | Exact user message + audit field. | Message: "write access not found for @login", plus the requester's **own** level when the query returns it. Audit `permission_evidence = {write_found: bool, level: <requester level or none>}`. Nothing about other users, ever. |
| A-10 | What "distinguishes current vs stale" means for `ALREADY_APPROVED` when stale means re-approve. | User message + audit field. | `ALREADY_APPROVED` fires **only** for the current head SHA (message includes the short SHA). Stale → approve, and the success screen shows a hint that the earlier approval was on an older commit. Audit field `prior_approval = none, current or stale`. |
| A-11 | Form validation failures (malformed URL, disallowed host, reason length) have **no denial code**, yet S3 says every request emits an event and parse is lifecycle step 2. | Policy code enum, templates, integration tests per code. | Add code **`INVALID_REQUEST`** (outcome `DENIED`) and re-render the form with an inline error. Requests with no valid session redirect to login with **no** audit event (no requester exists). CSRF failure returns 403 with an ordinary warn line and no audit event. **Needs PRD-owner ack** (adds a code to S2). |
| A-12 | The collaborator pagination cap ("a sane max") is unspecified. | Bounded loop + failure mode. | Cap at 10 pages (1,000 collaborators). Exceeding the cap fails closed as `ERROR` with detail `permission_lookup_truncated`. Moot if A-4 lands a login-filtered query. |
| A-13 | Cooldown accounting: what consumes quota? Also, `x/time/rate` is a token bucket, not a rolling window. | Policy inputs, `internal/ratelimit` API, retry-after. | Only requests that reach step 9 (an approval attempt) consume quota. Check both windows before consuming either. Keys: user **ID** (not login) and lowercased `owner/repo`. Implement as a token bucket with rate N/h and burst N (accepted approximation of a rolling window, since the PRD names the library). `retry-after` = reservation delay rounded up to whole seconds. |
| A-14 | The exact review body and marker text are unspecified, but R9's fallback depends on a stable marker. | Idempotency fallback; tests assert the exact body. | Fixed template. Line 1: `🚨 break-glass approval via autopen` (the stable marker). Then `Requested by: @<login>`, `Request ID: <id>`, and `Reason:` followed by the reason as a Markdown quote block. @-mentions inside the reason will notify on GitHub; accepted. |
| A-15 | The HTTP-level `POST /requests` limit has no value, and `RATE_LIMITED` vs `COOLDOWN` semantics are not spelled out. | Code mapping + middleware. | `RATE_LIMITED` = HTTP-level limiter keyed by authenticated user ID, checked after authn and before parse. Hard-coded at 1 request per 6 s with burst 5, not configurable. It emits an audit event (`DENIED` / `RATE_LIMITED`). `COOLDOWN` = the policy windows (A-13). GitHub 403/429 → `ERROR` (REQ-33). |
| A-16 | "Allowed GitHub domain (default github.com)" has no config var. The OAuth web host and GraphQL endpoint for GHES are unspecified. | PR-URL parser, OAuth URLs, GraphQL client. | Derive everything from `GITHUB_API_BASE` with **no new var**. `https://api.github.com` → web `https://github.com`, GraphQL `https://api.github.com/graphql`. `https://<host>/api/v3` → web `https://<host>`, GraphQL `https://<host>/api/graphql`. The PR URL host must exactly equal the web host. |
| A-17 | Which commit does the approval apply to if the head moves between the check and the approve call? | Correctness of approve-what-was-checked. | Send `commit_id` = the `head.sha` read in step 4. If GitHub rejects it because the head moved, return `ERROR` with a "PR changed, retry" message. |
| A-18 | `ERROR` "with code" has no defined code; there's no request deadline for the 30 s KPI. | Audit fields; KPI 1. | `ERROR` + `error_detail` `{github_status, github_request_id (X-GitHub-Request-Id), retry_after}`. One per-request context deadline of **25 s** across all GitHub calls; on timeout, `ERROR` with detail `timeout`. |
| A-19 | Audit event field names / shape are not specified (only the field list). | `internal/audit`, every integration assertion, the security team's queries. | `msg=break_glass`, snake_case fields: `request_id, requester_login, requester_id, repo, pr_number, pr_url, pr_head_sha, pr_title, reason, installation_found, installation_id, permission_evidence, prior_approval, outcome, code, error_detail, review_url, received_at, decided_at, github_completed_at` (RFC 3339 UTC). Non-audit lines (login, probes) still carry `request_id`. **Planner pins this before fan-out.** |
| A-20 | The request ID format is unspecified. | Correlation across UI, review body, logs. | 16 random bytes from `crypto/rand`, hex-encoded, generated per HTTP request. Returned in the `X-Request-Id` header and shown on result pages. |
| A-21 | Where the OAuth `state` lives in a stateless service. | Callback validation. | A short-lived (10 min) encrypted cookie sealed with `SESSION_KEY`, `HttpOnly`, `Secure`, `SameSite=Lax`, cleared on callback. |
| A-22 | Is the code-owner caveat always shown, or only when detected? | Detection needs extra App permissions. | Always shown, static text. Detection would need more permissions (against least privilege) and counts as repo-settings work (OOS-6). |
| A-23 | `/readyz` semantics; whether `/metrics` is exposed publicly; the metrics library. | Probes, Ingress rules, dependency list. | `/readyz` = config valid, App key parsed, not shutting down; no GitHub calls. `/metrics`, `/healthz` and `/readyz` are unauthenticated on the listener but **excluded from the Ingress** (scraped in-cluster). Library: `prometheus/client_golang`, a new dependency not listed in AGENTS.md. |
| A-24 | `/logout` method is unspecified (a GET logout is CSRF-able). | Route + template. | `POST /logout` with the CSRF token, from a button on authenticated pages. |
| A-25 | The PRD says the "only in-memory state is rate limiting", but it also mandates a 60 s `GET /user` cache and a 1 h installation-token cache. | Avoids a false stateful-design objection. | Both caches are allowed (the PRD mandates them). Neither is durable or correctness-bearing. The `GET /user` cache is keyed by the SHA-256 of the token, never the raw token. |
| A-26 | GitHub App user tokens may expire and come with refresh tokens. | Session lifetime. | No refresh (OOS-19). Session TTL is 8 h. On 401 → clear the cookie and re-login (REQ-38). |
| A-27 | k8s specifics are unknown: namespace, image name/registry, ingress class, hostname, TLS issuer, resource sizes, shutdown timing. | Manifests + runbook. | Plain YAML under `deploy/k8s/` with clearly marked placeholders documented in the runbook. Requests 50m/64Mi, limits 500m/128Mi. Non-root, read-only root filesystem. `terminationGracePeriodSeconds: 30` with an in-app shutdown timeout of 25 s. |
| A-28 | A PDB on a 1-replica Deployment: `minAvailable: 1` blocks node drains forever. | Cluster operability. | `maxUnavailable: 1`. It satisfies the PRD's "PDB" item without blocking drains. The runbook notes the brief outage during a drain (accepted under R5). |
| A-29 | Dockerfile base image and image publishing are unspecified. | Build + supply chain. | Multi-stage `golang:1.27` → `gcr.io/distroless/static-debian12:nonroot`, `CGO_ENABLED=0`, port 8080. No registry push in MVP (OOS-22). |
| A-30 | Which CI platform? The repo is hosted on Forgejo. | CI config location/syntax. | Forgejo Actions at `.forgejo/workflows/ci.yml`: `go build ./...`, `go vet ./...`, `go test -race ./...`, `golangci-lint run`. The E2E job runs only when its secrets are present. **Runner availability is unverified**; check during the CI card. |
| A-31 | E2E "real login with a throwaway account": automating GitHub's login UI (2FA, device verification, possible anti-bot challenges) is brittle. | Gated E2E design. | E2E uses a user access token for the throwaway account, minted out of band and stored as a CI secret. The test builds the session cookie itself with `internal/session` and the test `SESSION_KEY`. **No test-only hooks in production code.** The real OAuth redirect/callback is covered by the httptest integration suite. |
| A-32 | How "no secrets in logs" is asserted. | REQ-17 test design. | An integration test captures all slog output across every outcome code plus the login / cancel / revoked flows. It asserts the absence of: PEM body fragments, `SESSION_KEY` (raw + base64), client secret (A-1), the installation and user tokens issued by the fakes, and cookie values. |
| A-33 | CSP value is unspecified. | Header middleware. | `default-src 'none'; style-src 'self'; img-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'`. CSS is embedded with `embed` and served from `/static/`. No inline script or style. |
| A-34 | AGENTS.md requires license headers on Go files but gives no header text. | Every new Go file. | `// Copyright 2026 The autopen Authors` + `// SPDX-License-Identifier: Apache-2.0`. |
| A-35 | AGENTS.md points to `PRD.md`, but the file is `docs/PRD.md`. | Agent navigation. | Fix the pointer in a later docs change. Out of this card's scope. |
| A-36 | Dependency versions are unpinned (go-github major version, githubv4, x/time). | `go.mod`. | Latest stable at scaffold time, recorded in `go.mod` / `go.sum`. `go` directive `1.27`. |

Already resolved by the PRD (not ambiguities): drafts allowed (`ALLOW_DRAFTS=true`, which settles the diagram's "draft allowed?"), `REQUIRE_AUTHOR=false` (D1), no alerting (D2), Kubernetes single replica (D3), new standalone App (D4), concurrent duplicates acceptable (R10).

---

## 4. Repository Inventory (what exists today)

**Tree at `main` / `f4ab809`** (2 commits: `2909725 Initial commit`, `f4ab809 prd`; remote `origin` = `ssh://git@forgejo.tailf3731.ts.net/gigawhat/autopen.git`):

| Path | State | Reuse |
|---|---|---|
| `LICENSE` | Apache-2.0 full text (73 lines) | Keep. Header convention A-34. |
| `README.md` | Stub: `# autopen` (2 lines) | Replace (REQ-50). |
| `AGENTS.md` | 35 lines: stack, commands, conventions | Conventions below. Fix PRD path (A-35). |
| `docs/PRD.md` | Draft v2, 223 lines | Source of truth. |
| `docs/notes/mvp-scope-audit.md` | This file (added by t_7d662bfd) | Planning reference. |

**Absent (must be created by MVP work):** `go.mod`/`go.sum`, any `.go` source, `cmd/`, `internal/`, tests, CI config (`.forgejo/` / `.github/`), `.golangci.yml`, `Makefile`, `.gitignore`, `Dockerfile`, k8s manifests, `docs/runbook.md`. No migrations (none needed: no database, OOS-3).

**Build / test / lint commands.** These are the exact commands from AGENTS.md. **None can run yet**: there is no Go module, and AGENTS.md says they "apply once the Go module exists".

```sh
go build ./...      # build
go test ./...       # unit + httptest integration
golangci-lint run   # lint
```

Check run on 2026-12-10: `go build ./...` exits 1 with `pattern ./...: directory prefix . does not contain main module or its selected dependencies`. The scaffold card must create `go.mod` before any of these commands are usable as gates.

**Host toolchain** (checked 2026-12-10 on the planning host): `go version go1.27.4 darwin/arm64` is present. `golangci-lint` is **not installed** (needed locally and in CI; no config file exists). `docker` and `kubectl` are present (`/opt/homebrew/bin`).

**Conventions to reuse (AGENTS.md):**
- Module path `forgejo.tailf3731.ts.net/gigawhat/autopen`. Layout `cmd/autopen` + `internal/{config,session,githubapp,policy,audit,ratelimit,web}`.
- Libraries named by the PRD and AGENTS.md: `google/go-github` (REST), `shurcooL/githubv4` (GraphQL), `golang.org/x/time/rate`, stdlib `log/slog`, `net/http`, `html/template`. One addition: `prometheus/client_golang` (A-23).
- `internal/policy` stays pure, with no I/O, and is the table-tested core.
- Conventional Commits: `<type>: <imperative summary>` ≤ 72 chars; types `feat, fix, docs, refactor, test, chore, ci`.
- Apache-2.0 license header on every new Go file.
- Planned runbook path: `docs/runbook.md`.
- Shared integration branch: `feat/mvp`, created from `main` by this card.

---

## 5. Implications for downstream planning

- **Critical path:** scaffold (`go.mod`, `.gitignore`, lint config, CI skeleton) → **spike** (A-1..A-5, A-6 matrix) → `internal/githubapp` (installation, PR, permission, reviews, approve) → `internal/web` request handler wiring → httptest integration suite for every code → gated E2E.
- **Parallel, off the critical path, after scaffold:** `internal/config`, `internal/session` (crypto, cookies, CSRF, state cookie), `internal/policy` + table tests, `internal/audit` (schema A-19), `internal/ratelimit`, templates + security headers, `/healthz` `/readyz` `/metrics`, Dockerfile, k8s manifests, README, runbook.
- **Owner acks to collect** (can run alongside work, using the defaults above): A-1 (new env vars), A-2 (premise result), A-11 (`INVALID_REQUEST`).
- **Single-writer hotspots:** `internal/config` (every feature adds env vars) and the policy code enum. Fix the full var list (REQ-43 + A-1) and code list (REQ-9 + A-11) in one early card so later cards don't collide.

---

## SOURCES

- `/Users/jkeife/go/src/forgejo.tailf3731.ts.net/gigawhat/autopen/docs/PRD.md`: product requirements, Draft v2. Source of every REQ and OOS-1..17.
- `/Users/jkeife/go/src/forgejo.tailf3731.ts.net/gigawhat/autopen/AGENTS.md`: stack, build/test/lint commands, commit and license conventions.
- `/Users/jkeife/go/src/forgejo.tailf3731.ts.net/gigawhat/autopen/README.md`: current stub.
- `/Users/jkeife/go/src/forgejo.tailf3731.ts.net/gigawhat/autopen/LICENSE`: Apache-2.0 text.
- Repository tree + `git log` at `f4ab809`, and host toolchain checks (`go version`, `which golangci-lint docker kubectl`), run on 2026-12-10 during this card.
