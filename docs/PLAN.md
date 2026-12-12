# Implementation Plan — autopen MVP v0.1

- **Kanban:** t_52c1b823 (planner; parent planning task t_73ba974f). **PLANNING PASS ONLY** — this document contains no application code and opens no PR.
- **Date:** 2026-12-10
- **Status:** AUTHORITATIVE. This is the single source of truth for MVP implementation work. The three planning notes below are merged into it; where this doc and a note differ, this doc wins.
- **Merged from (all on `feat/mvp`):** `docs/notes/mvp-scope-audit.md` (00844c8) → MVP Scope + Open Questions; `docs/notes/architecture-and-contracts.md` (1918d60) → the five architecture sections; `docs/notes/verification-and-gates.md` (a830b2a) → phase gates, end-of-board gates, test matrix, coding standards. Upstream truth for REQ/OOS/A IDs: `docs/PRD.md` (f4ab809) + `AGENTS.md`.
- **How to use:** every implementation card cites IDs from this doc — requirements `REQ-n` (§MVP Scope), out-of-scope `OOS-n`, assumptions `A-1..A-52` (§Open Questions), components `C0..C13` (§Architecture), phases `Phase 0..7` = gates `P0..P7` (§Ordered Implementation Phases), commands numbered 1–12 (§Verification Strategy), end-of-board gate items `A1..A11 / B1..B9 / C1..C12` (§Gate Criteria), journeys `J1..J14` (§MVP Test Matrix). **IDs are stable — never renumber.**
- **Carried-forward declaration:** the planner changed **no** assumption in this pass. A-1..A-36 are quoted verbatim from the audit (including BLOCKING/NON-BLOCKING tags); A-37..A-52 are adopted verbatim from the architecture note. New material is confined to phase sequencing, profile ownership, rollback strategies, and the Git & Single-PR workflow.
- **Change rule:** a contract change (env var, `Code`, audit field, route, message string, file ownership, dependency) is a change to THIS doc first, then code + tests in the same or a following card. Where this doc conflicts with `docs/PRD.md`, the PRD wins unless the PRD owner acks the change (pending acks: A-1, A-2, A-11).
- **Workflow:** ALL MVP work lands on the single shared branch `feat/mvp`; exactly ONE PR (`feat/mvp` → `main`) is opened at the end by the final task. See §Git & Single-PR Workflow — those rules are non-negotiable.
- **Amendment (2026-12-11, t_9b247143, from Gate B t_9f7d5e1b):** §File Ownership Map gains **rules O-1…O-4** — O-1 splits `go.mod`/`go.sum` ownership into a **C0-only pin set** vs **any-card tidy bookkeeping** with a named no-pin-changed evidence command; O-2 scopes **planning artefacts** to their authoring planning card; O-3 resolves the Phase-0-vs-C12 `.forgejo/workflows/ci.yml` genesis contradiction in one place (delegate authorship); O-4 makes **map completeness a planner-side gate** instead of a reviewer's inference. Plan-text only: no REQ/OOS/A, contract, gate-outcome or shipped file changed. Gate B's **PASS** at `32b8665` and the MVP as shipped stand unchanged.

---

## MVP Scope

Two lists bound the MVP: the 55 PRD-traced requirements below (everything to build) and the 25 explicit out-of-scope items (everything to refuse). Every REQ appears in the architecture (§Architecture and Component Boundaries), in at least one phase (§Ordered Implementation Phases), and — for behavior-bearing REQs — in the test matrix (§MVP Test Matrix). Section-tag legend and tables verbatim from `docs/notes/mvp-scope-audit.md` §1–§2.

### In scope — 55 requirements (REQ-1..REQ-55)

Section tags: `§1` Executive Summary · `§2/S1..S4` user stories · `§2/NG` Non-Goals · `§4/Arch` Architecture Overview · `§4/Comp` component layout · `§4/Int` Integration Points · `§4/LC` Request Lifecycle · `§4/Test` Test Strategy · `§4/Sec` Security & Privacy · `§4/Dep` Deployment · `§4/Cfg` Configuration · `§5/MVP` Phased Rollout MVP · `§5/R#` Technical Risks · `§5/D#` Decisions · `§1/KPI#` success criteria.

### Product behavior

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

### Audit & privacy

| ID | Requirement | Source |
|---|---|---|
| REQ-14 | Every request (approved, denied or errored) emits **exactly one** structured JSON event to stdout via `slog`. Fields: request ID, requester login + user ID, repo, PR number / URL / head SHA, PR title, reason, permission evidence, outcome (`APPROVED`, `DENIED` or `ERROR`) + code, and timestamps (received, decision, GitHub completion). | §2/S3, §4/LC-10, §1/KPI4 |
| REQ-15 | Permission evidence covers only the requester's own account (write access found or not found). No other collaborator identity or permission appears in any log line. | §2/S3, §4/LC-6 |
| REQ-16 | Events are append-only by construction. No update or delete path exists anywhere in the service. Immutability and retention (≥ 13 months) are log-pipeline properties, documented in the runbook. | §2/S3, §4/Dep |
| REQ-17 | Secrets never appear in any log line, and CI asserts this. | §2/S3, §4/Sec, §4/Test, §5/R6 |
| REQ-18 | Every log line carries `request_id`. `LOG_LEVEL=debug` adds request traces. | §4/Int (Structured logging), §4/Cfg |
| REQ-19 | The audit event is a single event per request, logged synchronously. | §5/R7 |
| REQ-20 | Logs contain only the GitHub login, user ID, repo/PR metadata and the user's own reason text. Source code is never fetched. Reason text is template-escaped on render and stored verbatim in the log. | §4/Sec (Privacy) |

### Architecture & GitHub integration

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

### Web, session & security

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

### Operations & deployment

| ID | Requirement | Source |
|---|---|---|
| REQ-44 | `/healthz` is the liveness probe and `/readyz` the readiness probe. | §4/Dep, §4/Comp |
| REQ-45 | `/metrics` (Prometheus) on the same listener: request rate, outcome-code counters, latency histogram. This is infra self-monitoring, not alerting. | §4/Dep, §5/MVP |
| REQ-46 | Graceful shutdown. | §4/Comp |
| REQ-47 | Dockerfile. | §5/MVP |
| REQ-48 | k8s manifests: Deployment (`replicas: 1`), Service, Ingress + TLS, Secret/ConfigMap, PDB, resource limits, liveness/readiness probes. | §4/Dep, §4/Int (Kubernetes), §5/MVP |
| REQ-49 | Logs flow stdout → node log agent → pipeline. Retention ≥ 13 months is configured on the pipeline and documented. | §4/Dep |

### Documentation, tests, CI, spike

| ID | Requirement | Source |
|---|---|---|
| REQ-50 | A real `README.md` replacing the stub. | §5/MVP, AGENTS.md |
| REQ-51 | Runbook covering: GitHub App creation + installation, k8s deployment, the code-owner caveat, pipeline retention ≥ 13 months, immutability, and pipeline HA. AGENTS.md names the path `docs/runbook.md`. | §5/MVP, §2/S1, §2/S3, §4/Dep, §5/R7, AGENTS.md |
| REQ-52 | Unit tests: exhaustive table tests for policy (permission matrix × PR state × author mode × staleness × cooldowns), the PR-URL parser, and config validation. | §4/Test |
| REQ-53 | Integration tests with `httptest` fakes of GitHub REST + GraphQL. Full flow login → submit, asserting the exact approval call and the exact JSON event for **every** outcome code, and no secret material in any emitted line. Security regression tests for the CSRF token, cookie flags, OAuth `state` and no-secrets-in-logs, all run in CI. | §4/Test |
| REQ-54 | CI runs unit + httptest integration tests, plus E2E gated on CI secrets: a disposable GitHub org with the App installed, a throwaway account, and assertions that the review appears and that a non-writer is denied. | §4/Test, §5/MVP |
| REQ-55 | An implementation spike pins the GraphQL `installation` field shape, the App review author identity, the exact App permission matrix and the collaborator-role query shape, all **before** dependent MVP code lands. | §5/MVP, §4/Int, §5/R1, §5/R8, §5/R9 |

**Measurable targets carried by the requirements above** (§1/KPI): definitive outcome ≤ 30 s for 100 % of requests (REQ-5, A-18); p95 submit → approval < 10 s; zero approvals for non-writers (REQ-28, REQ-52); 100 % complete audit events (REQ-14). KPI 3's quarterly review, KPI 4's pipeline delivery > 99.9 %, KPI 5 (median < 5 min end to end) and KPI 6 (99.9 % availability) are measured **outside** the service. The MVP only has to emit the signals (REQ-14, REQ-44, REQ-45).

### Out of scope — 25 items (OOS-1..OOS-25)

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

### Scope guard — how the contracts keep every OOS item out

OOS-1..OOS-25 (audit §2) remain out of scope for the MVP. Cross-check against the contracts in this document: **no component, file, signature, route, dependency, or assumption in this doc implements any item below.** If a later card's plan introduces one of these, it is a scope change requiring a docs change first.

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

## Open Questions & Assumptions

Every ambiguity from the audit is carried forward **unchanged** — same IDs, same recommended assumptions, same BLOCKING / NON-BLOCKING tags — followed verbatim by the 16 assumptions the architecture note added (A-37..A-52), adopted unchanged as contracts. The spike (Phase 1, REQ-55) is the PRD's own mechanism for the five BLOCKING items; the owner acks A-1, A-2 and A-11 are collected in parallel and do not hold up scaffold, policy, session or audit work.

> Note: this pass ran with no network access, so I could not check GitHub API claims against live docs or the live GraphQL schema. Items that depend on GitHub API behaviour say so. Each one is routed to the spike (REQ-55), which is the PRD's own mechanism for exactly this.

### BLOCKING (A-1..A-5) — carried unchanged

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

### NON-BLOCKING (A-6..A-36) — carried unchanged; proceed with the default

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

### New assumptions pinned by the architecture (A-37..A-52) — adopted unchanged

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
| A-47 | k8s = 7 plain-YAML files under `deploy/k8s/`; every cluster-specific value is a `__UPPER_SNAKE_PLACEHOLDER__` documented in the runbook; Ingress routes only an explicit allowlist of the public UI paths (`/`, `/login/callback`, `/requests`, `/logout`, `/static/style.css`, each `pathType: Exact`; no catch-all, no `defaultBackend`), so `/metrics`, `/healthz`, `/readyz` have no rule and 404 at the edge. *Amended (t_60525905):* the original wording "exposes only `/`" was shorthand for "only the UI"; read literally, a `/` (Prefix) rule is the Kubernetes catch-all and published the ops paths (Gate C C12 FAIL at 77a26ef) | A-27's placeholder convention made precise; A-23/REQ-45: probes+metrics scraped in-cluster, never public — this rationale governs the wording. No-backend exclusion rules are API-server-rejected (k8s v1.37) and controller snippets are non-portable, so omission is the only portable exclusion. A new public route needs its own Exact rule (fails loud as an edge 404, never a silent ops leak) |
| A-48 | `Makefile` is an optional convenience wrapper for AGENTS.md commands — not a REQ target; drop it if it fights the tree | the audit lists it "absent, must be created" but no REQ names it |
| A-49 | `FetchPR` 404 (non-existent PR number) is reported as `PR_NOT_OPEN` | a wrong number is indistinguishable from a closed one to the caller; same message = no PR-existence leakage (mirrors REQ-26's no-leakage intent) |
| A-50 | Spike deliverables: `docs/notes/spike-github-api.md` + `test/fixtures/*.json`; spike code lives in a throwaway module outside the repo | keeps the main module clean (REQ-23) while making fixtures durable for C13 |
| A-51 | Integration tests run the full real stack with `GITHUBAPIBASE` pointed at a TLS `httptest` fake GitHub (REST + GraphQL + OAuth endpoints) — the A-16 configurable base URL is the test seam; **no client interface is introduced** | REQ-53 asks for httptest fakes *of the GitHub APIs*; the base URL already makes this possible without adding a layer the PRD doesn't require |
| A-52 | The user-facing message strings in `Interfaces / APIs` are pinned verbatim; changing one is a docs change + a C13 test change | REQ-53 asserts messages per code; A-9/A-10 fix their semantics, exact wording was open |

### Planner dispositions for fan-out

The five pre-fan-out decisions the parent flagged are **pinned** (all resolved inside this doc — workers must not re-decide them):

| Decision | Pinned where |
|---|---|
| A-1 OAuth flow + config contract | C2 13-var env table + C4 OAuth signatures + C10 Secret (this doc §Architecture / §Interfaces) |
| A-11 `INVALID_REQUEST` | in the `Code` enum (C5) + 400 status + form re-render (C8, A-40) |
| A-14 review body / marker | `ReviewMarkerLine` + `BuildReviewBody` (C4) |
| A-16 web-host / GraphQL derivation | `config.Config` derived fields (C2) + client base URLs (C4) |
| A-19 audit event schema | `audit.Event` struct + three example events (C6) |

**Blocking rule for cards:** no card in Phase 3 (C4) may finalize OAuth/GraphQL query shapes for A-3/A-4/A-5 before the Phase 1 gate P1 passes; A-2 failure (App approval does not satisfy required reviews) escalates to the PRD owner and blocks only the *approval* half of C4 — installation/permission/review-list work proceeds.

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

Fourteen MVP components (C0–C13), each listing concrete files (the single source for the File Ownership Map), what it owns, and what it explicitly does NOT own. **C14** follows C13 as the one **post-MVP** component id, introduced by `t_13738290` for the containerization/kustomize phase — it exists so that phase's files have an owner of record instead of being claimed twice.

#### C0 — Scaffold (repo-level build files)

- **Files:** `go.mod`, `go.sum`, `.gitignore`, `.golangci.yml`, `Makefile` (A-48, optional), `doc.go` + `doc_test.go` (root package doc + scaffold-integrity pin test; ratifies Phase-0 deviation D1 — gate P0's commands 4/5/7 are unsatisfiable on a zero-package tree, so the module needs one non-application package; review t_d831c1dd).
- **Owns:** Go module definition (module `forgejo.tailf3731.ts.net/gigawhat/autopen`, `go 1.27`, REQ-21); dependency set + versions (A-36: latest stable at scaffold time, recorded in `go.mod`/`go.sum`); lint config; ignore rules; optional make wrapper for AGENTS.md commands.
- **Does NOT own:** any application code, any test other than the root scaffold-integrity test (`doc_test.go`, D1), any file under `internal/`, `cmd/`, `docs/`, `deploy/`, and any **CI semantics** under `.forgejo/` — the Phase-0 CI skeleton is the one `.forgejo/` file C0 authors, and only as **C12's delegate** (ownership rule O-3). It equally does not own the **pin-set-exempt** part of `go.mod`/`go.sum`: those two files' `// indirect` and `go.sum` bookkeeping belongs to every card (rule O-1).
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
- **Owns:** multi-stage image `golang:1.27` → `gcr.io/distroless/static-debian12:nonroot`, `CGO_ENABLED=0`, port 8080 (A-29; **no registry push** — OOS-22); Deployment `replicas: 1` (REQ-1), probes (REQ-44), resources 50m/64Mi req, 500m/128Mi lim (A-27), non-root, read-only root fs, `terminationGracePeriodSeconds: 30` (A-27); Secret = `GITHUB_APP_PRIVATE_KEY`, `GITHUB_CLIENT_SECRET`, `SESSION_KEY`; ConfigMap = the other 10 vars (REQ-41/43); Ingress TLS routing **only the public UI allowlist** — `/`, `/login/callback`, `/requests`, `/logout`, `/static/style.css` (the non-ops rows of the HTTP API table), each `pathType: Exact`, no catch-all, no `defaultBackend` (A-47: `/metrics`, `/healthz`, `/readyz` have no rule, 404 at the edge, reachable in-cluster only — REQ-45, A-23); PDB `maxUnavailable: 1` (A-28).
- **Does NOT own:** image publishing/CD (OOS-22), Helm/NetworkPolicy/ServiceMonitor (OOS-21), HSTS (Ingress-concern, OOS-21), multi-replica/HPA (OOS-13).
- **REQs:** REQ-1, REQ-2 (Secret), REQ-41, REQ-42 (TLS for `Secure` cookies), REQ-44, REQ-45, REQ-47, REQ-48, REQ-49 (stdout only).
- **Placeholder convention (pinned by this doc):** every cluster-specific value (namespace, registry/image, hostname, TLS issuer, ingress class) is a `__UPPER_SNAKE_PLACEHOLDER__` token, each documented once in `docs/runbook.md` (C11). Manifests stay valid YAML for `kubectl apply` after substitution.

#### C11 — Documentation

- **Files:** `README.md` (replaces stub, REQ-50), `docs/runbook.md` (REQ-51, AGENTS.md path). *(The architecture note `docs/notes/architecture-and-contracts.md` was listed here in earlier revisions of this map; it is an O-2 planning artefact authored by the architecture planning card, and C11 owns no edit of it.)*
- **Owns:** README = what/why/quickstart (App install → submit → where logs go) + link to runbook; runbook = GitHub App creation (permission matrix A-6, callback URL registration, client secret handling) + installation, k8s deployment incl. placeholder table, the code-owner caveat (REQ-8, static text A-22), log-pipeline retention ≥ 13 months + immutability + HA (REQ-16/49, R7), GHES via `GITHUB_API_BASE` (A-16), drain/PDB note (A-28).
- **Does NOT own:** code, `docs/PRD.md` (frozen; changes need the PRD owner), `AGENTS.md` (frozen; the A-35 pointer fix is a later docs change, not MVP), the audit doc (frozen reference).
- **REQs:** REQ-8, REQ-16, REQ-40, REQ-48, REQ-49, REQ-50, REQ-51.

#### C12 — CI

- **Files:** `.forgejo/workflows/ci.yml` (A-30) — **C12 owns this file for its whole life; its initial skeleton is authored by Phase 0 as C12's delegate (File Ownership Map rule O-3), which is why one component writes it in two phases without a second owner ever existing.**
- **Owns:** Forgejo Actions workflow: `go build ./...`, `go vet ./...`, `go test -race ./...`, `golangci-lint run` (version pinned in the workflow; AGENTS.md commands, REQ-52/53 run here); gated E2E job (REQ-54) that runs only when its secrets are present (A-30: runner availability unverified — verify on this card).
- **Does NOT own:** image publishing/CD (OOS-22), lint rules (C0's `.golangci.yml`), test code (C5/C8/C13).
- **REQs:** REQ-17 (no-secrets assertion runs in CI), REQ-53 (integration in CI), REQ-54 (gated E2E).

#### C13 — Test suite (integration + E2E + fixtures)

- **Files:** `internal/web/web_test.go`, `internal/web/fakes_test.go` (both C13; distinct from C8's unit tests), `e2e/e2e_test.go`, `test/fixtures/*.json` (written by C1, read-only for C13).
- **Owns:** httptest integration of the **full stack** — real `config`/`session`/`githubapp`/`policy`/`audit`/`ratelimit` wired with `GitHubAPIBase` pointed at a TLS `httptest` fake GitHub (REST + GraphQL + OAuth endpoints; A-51), full flow login → submit, asserting the exact approval call + the exact audit JSON **for every outcome code**, plus the security regression set (REQ-53): CSRF token, cookie flags, OAuth `state`, no-secrets-in-logs (A-32: assert absence of PEM fragments, `SESSION_KEY` raw+base64, client secret, fake-issued tokens, cookie values); gated E2E (REQ-54, A-31): throwaway-account user token from a CI secret, session built with `internal/session` + test key, **no test-only hooks in production code**, asserting the review appears and a non-writer is denied.
- **Does NOT own:** unit tests (each package's component owns its own `_test.go` — C2, C5, C7, C8), fixtures' *content* (C1 captures them), CI wiring (C12).
- **REQs:** REQ-17, REQ-52 (as consumer of package tests via CI), REQ-53, REQ-54.

#### C14 — Kustomize rendering & validation toolchain (post-MVP id, added by t_13738290)

- **Files:** `scripts/*` (render / validate / parity-diff entrypoints, e.g. `scripts/validate-k8s.sh`), `test/k8s-baseline/*` (pre-migration render snapshots used by the parity check).
- **Owns:** the *tooling* that renders and checks the deployment surface — how `kustomize build` is invoked per overlay, how the rendered output is schema-validated (pinned validator + pinned Kubernetes version), which assertions are blocking vs advisory, how the pre/post-migration parity diff is normalised so a selector mutation cannot slip through, and the exit-code contract CI's job asserts. Local and CI must run the same entrypoint — that command line is C14's to define.
- **Does NOT own:** the manifests (`deploy/**` is C10), CI job text (`.forgejo/workflows/**` is C12 — C14 supplies the script, C12 supplies the job that calls it), the image and its context (`Dockerfile`, `.dockerignore`, `docker/*` are C10), the validation *design note* and *spec* (O-2 artefacts of `t_31a249e5`), or any application code.
- **Authoring cards:** `t_31a249e5` (spec + script skeletons + baseline capture), `t_eb84c0e4` (wires them into a C12 job; may fix a script minimally so the gate runs, which is a C14 edit it performs under C14's ownership, not a second owner).
- **REQs:** none. **This id adds no MVP requirement and reopens no OOS item:** REQ-1..55 and OOS-1..25 are unchanged by this amendment, including OOS-22 ("no registry push / CD") and OOS-21 ("no Helm") as statements about the MVP. Publishing and kustomize are the *owner's post-MVP scope*, requested through epics `t_f862a4d9` / `t_859ca62b` and recorded here as file ownership only; rewriting an OOS row's text is the PRD owner's call, not a map amendment's (so a later Gate B6 scope-guard review of a phase branch reads these rows as its boundary — anything that turns a phase file into an MVP-behaviour change, e.g. a new app env var or a widened ingress allowlist, is out of this phase's authority).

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

## File Ownership Map

Single-writer rule: **each file has exactly one owning component; no other component's card may create or modify it.** Directory-level notes are convenience only — the per-file table governs. Frozen files (no owner; any change is a scope/docs change outside MVP) are listed last. Hotspots (audit §5) are marked.

**Scope of this map.** The map governs every path that **lands on the implementation branch**, and a path counts as owned if it is covered by **either** a table row **or** one of the four ownership rules O-1…O-4 below (Gate B, t_9b247143). Rule coverage is not a loophole: it is the part of the contract that describes ownership which is *declarative* (one owner of a decision) rather than *exclusive* (one writer of bytes). A B4 reviewer must cross-check a card's file list against the rows **and** the rules, and fail a card only when neither covers it.

### O-1 — `go.mod` / `go.sum`: C0 owns the pin set, every card owns its own tidy bookkeeping

The dependency decision and the lockfile bytes have different owners. Both halves are binding:

- **Pin set — C0 only.** The module path, the `go` directive, and every **direct** `require` (path + version) form the A-36 pin set. No other card may add, drop, re-scope or bump an entry; changing the pin set is a change to §Key Dependencies + this doc first (change rule, §Git workflow intro).
- **Tidy bookkeeping — any card.** Any card may run `go mod tidy` / `go mod download` and commit the result, to materialise lockfile entries for imports this plan **already sanctions** for that card. This is not optional and not a violation: a pinned-but-unimported module has no `go.sum` zip hash until some card imports it, so a stricter reading of the single-writer rule is **unsatisfiable for the first card that imports anything** (observed: C4 `f30a35b` +6 `go.mod`/+11 `go.sum`, C7 `22735db` +1 `go.sum`, C8 `401b4b3` +8/−1 `go.mod`/+29 `go.sum` — every one unavoidable tidy output for a pinned dependency, no pin changed). Removing an `// indirect` entry that no package imports any more is bookkeeping too (observed: `golang.org/x/oauth2` dropped by C8's tidy).
- **Every card that touches either file must state that it changed no pin, with this evidence in its completion metadata** — `PIN CHANGED` must not appear:

  ```sh
  # Direct-require block (the C0 pin set) at C0's commit vs the card's tree.
  C0=$(git log --format=%h --reverse --diff-filter=A feat/mvp -- go.mod | head -1)
  pinset() { grep -v '// indirect' | awk '
      /^require[ \t]*\(/ {b=1; next}
      b && /^[ \t]*\)/   {b=0; next}
      b {gsub(/^[ \t]+|[ \t]+$/,""); if (length($0)) print; next}
      /^require[ \t]+/   {sub(/^require[ \t]+/,""); print; next}
      /^(module|go)[ \t]/ {print}'; }
  diff <(git show "$C0:go.mod" | pinset) <(pinset < go.mod) \
    && echo "PIN SET UNCHANGED" || echo "PIN CHANGED -- C0-only, escalate"
  ```

  `git show <rev>:go.mod | pinset` works equally well for reviewing someone else's commit.
- **Review aid (not a contract change):** the C0 root test `TestModuleContract` (`doc_test.go`) fails on a pin bump or a changed module path/`go` directive under command 7, so a pin change cannot pass a card gate silently. It cannot see an *added* direct require — the `pinset` diff above is the authoritative check.

### O-2 — Planning artefacts are owned by their authoring card, not by an implementation component

Notes written during the **planning pass** — `docs/PLAN.md` and the planning cards' `docs/notes/*.md` — are owned by the planning card that created them and are **frozen for implementation cards** (cite them, never edit them). They need no implementation owner, and a B4 reviewer must not read such a path as "unowned, therefore a violation". The rows below name each authoring card so the map stays complete without an inference, and the catch-all row covers the next board's notes.

**Not everything under `docs/notes/` is a planning artefact**: `docs/notes/spike-github-api.md` is C1's **implementation** deliverable (REQ-55) and keeps its C1 row, and `docs/runbook.md` is C11's. The discriminator is *which kind of card authored the path*, not the directory. Contract edits (a `Code`, an env var, a route, a message string, **file ownership itself**) go to `docs/PLAN.md` through a planner card, never into a note.

### O-3 — Delegate authorship: Phase 0 may create a later component's file when its own gate needs it

Gate P0 cannot be green without a CI run (A-30), so **Phase 0 authors the `.forgejo/workflows/ci.yml` skeleton as C12's delegate**: one commit, minimal jobs (commands 2/4/7/5), created before C12's card exists. **C12 is and stays the owner of record** and the sole author of everything after the skeleton — job semantics, the gated E2E job, toolchain pins (observed: skeleton `eefc5c5`, then C12's own `77a26ef`). This is a **single-delegate hand-off, not a second writer**: at no commit could two cards edit the file.

This rule is the **one place** the Phase-0/C12 question is answered; §Architecture C0/C12 and §Phase 0 now cross-reference O-3 instead of restating it. C0's "does NOT own `.forgejo/`" means *no CI semantics* — the P0 skeleton is the sole exception, granted by O-3. No other path has a delegate: if a future gate needs one, it is added here as O-3b, never by silent convention.

**O-3b — post-MVP call-site delegates (containerization + kustomize phase; added by t_13738290, the second delegate this section was always reserved for).** The MVP is merged and two post-MVP efforts (`feat/container-image`, `feat/kustomize-deploy`, owner epics t_f862a4d9 / t_859ca62b) must touch MVP-owned repo files while migrating the deployment surface: a manifest tree that moves to `deploy/k8s/base/` breaks every path in the make targets, the ignore file, and the runbook's commands. Rather than let a phase card edit a file it does not own *informally*, exactly these four MVP files gain a narrow delegate — and nothing else does:

- **`Makefile` (C0)** — delegates: `t_e821ff9e`, then `t_eb84c0e4`. Permitted: **add** targets that invoke the new render/validate entrypoints. Never: change an existing target's semantics or the commands 2/3/4/5/7 the gate depends on.
- **`.gitignore` (C0)** — delegate: `t_eb84c0e4`. Permitted: **add** entries for this phase's build output (`rendered/`, downloaded tool binaries). Never: remove an entry (an ignore change that un-ignores a secret path is a Gate C concern, not bookkeeping).
- **`README.md` (C11)** — delegate: `t_eb84c0e4`. Permitted: add the new command line(s) to the build/deploy section.
- **`docs/runbook.md` (C11)** — delegate: `t_e821ff9e`. Permitted: update **path and command references** to migrated manifests. Never: the §3.2 ingress row's public-path-allowlist wording, the placeholder table, or the App-permission matrix — Gate C C12 (A-47) and REQ-51 rest on that text, and it is C11's to change.

Two constraints make this a hand-off rather than a second writer, the same construction that makes O-3 safe: **(a)** each file above is touched by at most one card per branch, in the board's own parent order (`t_a506fae7` → `t_e821ff9e` → `t_eb84c0e4`); **(b)** no delegate may move contract *content* — env var, ingress path, placeholder, message string or `Code` stays where its owner put it. Anything beyond the permitted edit is a planner amendment to this document, not a delegate edit. **A delegate outside this list is O-3c, decided here — never by silent convention.**

### O-4 — Map completeness is a planning-card gate, not a reviewer's inference

Before fan-out (and on any plan revision), the planner runs the coverage check: **every path the branch carries must be covered by a row or by O-1…O-3**; a miss is a plan defect fixed here, not a card violation. Catch-all rows and collision rules may describe a path, but a path the map reaches only by *inference* gets its own row (this is why `internal/web/requests_test.go` and `testutil_test.go` are now listed). Run from the repo root — it prints one `UNMAPPED` line per miss and exits non-zero; against the pre-O-4 map it returns exactly the five paths Gate B listed, and against this revision it returns none:

```sh
PLAN=docs/PLAN.md BASE=main BRANCH=feat/mvp
T=$(mktemp -d)
# rows = first table cell of each map row (keeping its `*` glob) + the **Frozen** line's paths
awk '
  /^## File Ownership Map/ {inmap=1; next}
  /^## / {inmap=0}
  inmap && /^\|/ {
    split($0, cell, "|"); c=cell[2]
    gsub(/[`\t ]/, "", c); gsub(/^-+$/, "", c)
    sub(/\(unit\)$/, "", c)
    if (c != "" && c != "File" && c !~ / /) print c
  }
  inmap && /^\*\*Frozen/ {
    while (match($0, /`[^`]+`/)) { print substr($0, RSTART+1, RLENGTH-2); $0=substr($0, RSTART+RLENGTH) }
  }' "$PLAN" | sed 's#/$##' | sort -u > "$T/rows"
git diff --name-only "$BASE...$BRANCH" | sort -u > "$T/paths"
: > "$T/unmapped"
while IFS= read -r p; do
  hit=0
  while IFS= read -r r; do
    [ -n "$r" ] || continue
    case "$p" in $r) hit=1; break ;; esac   # unquoted $r => shell glob match
  done < "$T/rows"
  [ "$hit" -eq 1 ] || echo "$p" >> "$T/unmapped"
done < "$T/paths"
sed 's/^/UNMAPPED: /' "$T/unmapped"
[ ! -s "$T/unmapped" ] && echo "MAP COMPLETE"
```

Hotspots (audit §5) are marked in the Notes column and are the paths most likely to produce a collision if a card is decomposed wrong; `docs/PLAN.md` itself is one of them (see the ingress phrasing hotspot, t_60525905).

**Pre-flight for the post-MVP phase (t_13738290).** The rows marked *O-4 gap closed by t_13738290* below were added **before** that phase's cards were dispatched, which is what "before fan-out" means once the MVP has merged: the check runs green on the phase branch instead of rediscovering the gap at its own Gate B. The failure mode is on record twice — Gate B gap #2 (`t_9f7d5e1b`: unlisted paths made B4 unsatisfiable) and then, one phase later, `t_946a297e`'s post-merge grep showing the freshly amended map still had **0** mentions of `.dockerignore` or `kustomize` while four next-phase cards were already `ready`, with the two planner epics sitting *downstream* of those cards and therefore unable to add the rows in time. Two consequences bind the phase:

- **An unmapped new path is a plan defect, not a card violation.** Every card in this phase lists every path it creates in its completion metadata (`changed_files` + `new_paths`) and never edits this file to map them itself — one card (a planner card) owns the map per phase, so two cards can never write the same section. The planner adds the row and re-runs O-4.
- **A row whose note names a branch or a card is a sequencing claim, not a licence.** `deploy/k8s/base`/`overlays` and `.forgejo/workflows/` are single-author paths spread across two branches; rules 8 and 9 under *Collision guidance* decide who goes first.

| File | Owner | Notes |
|---|---|---|
| `go.mod` | **C0 (pin set)** | module `forgejo.tailf3731.ts.net/gigawhat/autopen`, `go 1.27`, versions per A-36. **Direct requires: C0 only. `// indirect` + tidy churn: any card, rule O-1** |
| `go.sum` | **C0 (pin set)** | lockfile. Hashes materialise per card as pinned modules are first imported — **any card may append, rule O-1** |
| `.gitignore` | C0 | Go build artifacts, local binaries |
| `.golangci.yml` | C0 | enables the AGENTS.md lint gate |
| `Makefile` | C0 | optional convenience wrapper (A-48) |
| `doc.go` | C0 | root package doc (review ratification D1: gate P0 needs ≥ 1 package) |
| `doc_test.go` | C0 | scaffold-integrity test pinning the A-36 contract (module path, `go 1.27`, pinned deps) |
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
| `internal/web/requests_test.go` | C8 | unit: the 10-step lifecycle per outcome code (REQ-32/52); explicit row (O-4) — was inference-only |
| `internal/web/testutil_test.go` | C8 | unit harness: GitHub emulator + wiring/assert helpers for every C8 test (O-4 explicit) |
| `internal/web/web_test.go` | **C13** | httptest full-flow integration, every code, security regression (REQ-53, A-32, A-51) |
| `internal/web/fakes_test.go` | **C13** | TLS fake GitHub (REST+GraphQL+OAuth); consumes `test/fixtures/` read-only |
| `Dockerfile` | C10 | A-29 |
| `deploy/k8s/namespace.yaml` | C10 | A-27 placeholder |
| `deploy/k8s/configmap.yaml` | C10 | the 10 non-secret vars (REQ-43) |
| `deploy/k8s/secret.yaml` | C10 | 3 secrets (REQ-41); placeholders only, never real keys |
| `deploy/k8s/deployment.yaml` | C10 | replicas 1, probes, resources, non-root, 30 s grace (REQ-44/48, A-27) |
| `deploy/k8s/service.yaml` | C10 | ClusterIP 80→8080 |
| `deploy/k8s/ingress.yaml` | C10 | TLS; Exact-path allowlist of the 5 public UI paths, no catch-all (A-47) |
| `deploy/k8s/pdb.yaml` | C10 | `maxUnavailable: 1` (A-28) |
| `.dockerignore` | C10 | **O-4 gap closed by t_13738290** (the map had 0 mentions while `t_2b9c6d22` was already `ready`): image build context — excludes `.git/`, build/vendor caches, `test/`, `docs/`, local env files, secret material, CI config. Same surface as the `Dockerfile` row above, therefore the same owner; no card may claim it separately |
| `docker/*` | C10 | image build-support only: an entrypoint wrapper or digest-pinned base notes, if `t_2b9c6d22` needs any (its card text authorises "minimal build-support files"; the distroless static entrypoint may make this empty, and an unused row costs nothing). The Dockerfile itself stays at the repo root — A-29, do not move it |
| `.hadolint.yaml` | C10 | hadolint config for the Dockerfile, by analogy with C0's `.golangci.yml`: linter config belongs to the surface it lints, not to CI. Any **other** new root tool-config file (`trivy`/`kubeconform`/`conftest` config, `.snyk`) needs its own row here first — O-4, not silent convention |
| `docs/notes/container-image.md` | C10 | the image handoff note `t_2b9c6d22` owes the downstream cards: runtime port, ENTRYPOINT, health/probe path, required env vars (as a **pointer to C2's contract**, never a restatement of it), the image-reference convention, final size. An implementation card's own note keeps a specific row (the O-2 discriminator); naming the file now is what keeps the note from landing unmapped |
| `deploy/k8s/kustomization.yaml` | C10 | only if a top-level aggregator is added; the rendering entrypoint stays `deploy/k8s/overlays/<env>` as documented in `deploy/README.md` |
| `deploy/k8s/base/kustomization.yaml` | C10 | **O-4 gap closed by t_13738290** (0 `kustomize` mentions in the map). The base resource list + `images:`/label transformers. Layout author of record: `t_70f9e104` on `feat/container-image` (collision rule 8) |
| `deploy/k8s/base/*` | C10 | shared manifests relocated out of `deploy/k8s/` plus base-side patches. The seven flat rows above stay in the map because the move shows up as a deletion under each of their own names — a rename is still a change to an owned path |
| `deploy/k8s/overlays/*/kustomization.yaml` | C10 | one overlay per environment that actually exists today — `t_a506fae7`'s inventory is the authority on which environments those are; inventing one is a scope change, not a kustomize detail |
| `deploy/k8s/overlays/*/*` | C10 | overlay patches (strategic-merge or JSON6902), env values files, optional PDB/HPA components. **HOTSPOT (t_13738290):** `t_70f9e104` and `t_e821ff9e` both target this tree from *different* branches — see collision rule 8 for the single-layout-author decision and the branch order |
| `deploy/k8s/components/*` | C10 | kustomize components, if the phase expresses PDB/HPA as components instead of overlay files (a `t_70f9e104`/`t_e821ff9e` implementation choice; either shape is C10's) |
| `deploy/README.md` | C10 | deploy/rollback how-to: `kubectl apply -k <overlay>`, pinning an immutable image tag, registry pull-secret creation. **Single writer this phase: `t_70f9e104`** — `t_38eed5e3` documents repo/registry settings in its own workflow header comment instead of appending here, because both cards are live on `feat/container-image` (collision rule 9) |
| `.forgejo/workflows/ci.yml` | C12 | A-30 + gated E2E; **skeleton authored by Phase 0 as C12's delegate — rule O-3** |
| `.forgejo/workflows/container-image.yml` | **C12** | **O-4 gap closed by t_13738290**: the image publish pipeline is a new *file*, but CI files have one owner, so this is a C12 file, not a new owner. Only justified as a separate file because publishing needs a `push` to the default branch trigger plus registry-write permissions the PR jobs must never carry; `t_38eed5e3` authors it as C12's delegate for this phase (O-3b style hand-off, single writer per file — collision rule 9) |
| `.forgejo/workflows/*.yml` | **C12** | the whole `.forgejo/` tree is C12's: any further workflow this phase wants (manifest validation, render artifact upload) is a **C12 job or C12 file**, never a second owner. `t_eb84c0e4`'s validation job belongs in `ci.yml` (extend, don't fork); the row exists so a new workflow file is covered by a row rather than by inference |
| `README.md` | C11 | replaces stub (REQ-50) |
| `docs/runbook.md` | C11 | REQ-51 |
| `docs/notes/architecture-and-contracts.md` | planning (t_a138ea56) | **O-2 planning artefact** — the C11 row that used to claim this file was approximate: the note was authored by the architecture planning card and merged into §Architecture; C11 owns no edit of it |
| `docs/notes/spike-github-api.md` | **C1** | REQ-55 findings |
| `docs/notes/mvp-scope-audit.md` | planning (t_7d662bfd) | **O-2 planning artefact**; also on the frozen list — no card edits it |
| `docs/notes/verification-and-gates.md` | planning (t_7de1cc12, `a830b2a`) | **O-2 planning artefact** — gates/commands/Coding Standards source, merged verbatim |
| `docs/notes/board-manifest.md` | planning (t_d69e2106, `40da798`) | **O-2 planning artefact** — the 18-card board manifest |
| `docs/notes/board-summary.md` | planning (t_73ba974f, `6b5429d`+`1e827a9`) | **O-2 planning artefact** — planning-pass review summary |
| `docs/kustomize-migration.md` | post-MVP planning artefact (**t_a506fae7**) | **O-4 gap closed by t_13738290**; O-2's rule with a post-MVP author: the inventory + target layout the migration builds against, owned by its authoring card and frozen for the others. `t_e821ff9e` may append a short *Deviations* section in the same commit as the layout change it deviates from (sequential cards on one branch — never concurrent writers), but may not rewrite the inventory. If the note's target tree contradicts the `deploy/k8s/base` / `deploy/k8s/overlays/<env>` shape pinned above, the note escalates to a planner card; the map wins |
| `docs/k8s-validation.md` | post-MVP planning artefact (**t_31a249e5**) | **O-4 gap closed by t_13738290**; the validation spec: pinned toolchain versions, blocking vs advisory checks, the parity-diff method, failure ergonomics. `t_eb84c0e4` implements it and does not own it — a check it cannot implement is downgraded to advisory in the PR body, per its own card text, not deleted silently |
| `docs/security/container-image-review.md` | review artefact (**t_b0bf6f35**) | O-2 analogue for this phase's security note: finding, severity, disposition, rationale. It does **not** restate or amend Gate C's verdict (Gate C `PASS` at `6a47aeb` stands as history; this is new scope reviewed on new files) |
| `docs/security/*.md` | the review card that authors it | **O-2 analogue catch-all**, same construction as `docs/notes/*.md`: a phase review note needs no implementation-component owner and is frozen for the other cards; an implementation card's own note still keeps a specific row |
| `docs/notes/*.md` (any other planning-pass note) | the planning card that authors it | **O-2 catch-all**: planning-pass artefacts need no implementation owner and are frozen for implementation cards; an implementation card's own note keeps a specific row (C1's spike note does) |
| `test/fixtures/*.json` | **C1** | captured GitHub responses; read-only for C13 |
| `scripts/*` | **C14** | **O-4 gap closed by t_13738290**: this phase's new top-level directory, and no MVP component owns tooling. Contents: `scripts/validate-k8s.sh` (`t_31a249e5` authors, `t_eb84c0e4` invokes), `scripts/render-k8s.sh`, `scripts/parity-diff.sh`. **Tooling only** — never application code, and not image build-support (that is `docker/*`, C10). C0's `Makefile` may call these via the O-3b delegate |
| `test/k8s-baseline/*` | **C14** | **O-4 gap closed by t_13738290**: pre-migration render snapshots for the parity check (`t_31a249e5`). Transient by design — the validation spec decides when they are archived or deleted, and this row covers the deletion too. Distinct from `test/fixtures/` (C1's captured GitHub responses, read-only for C13) |
| `e2e/e2e_test.go` | **C13** | gated E2E (REQ-54, A-31) |
| `docs/PLAN.md` | planner (t_52c1b823; amendments t_d831c1dd, t_60525905, **t_9b247143**, **t_13738290**) | this document — the authoritative plan; contract changes land here first (collision rules 1–2, O-2, O-4). **Collision rule 10:** one planner card owns the map per phase and no implementation card edits it, which is why `t_13738290` adds this phase's rows *before* the phase's cards run rather than after |

**Frozen (no owner — any change is out of MVP scope):** `LICENSE`, `AGENTS.md` (the A-35 pointer fix is a later docs change), `docs/PRD.md`, `docs/notes/mvp-scope-audit.md`.

**New top-level directories introduced (A-45):** `test/` (fixtures) and `e2e/` (gated E2E) — both test-only; the PRD component layout (REQ-23) for the application itself is unchanged. **Post-MVP addition (t_13738290):** `scripts/` joins that list as tooling-only (C14) — no application package moves into it and REQ-23's layout for the service itself is still unchanged.

**Paths deliberately absent from the table (their appearance on a phase branch is a defect to escalate, not a gap to paper over by adding a row):**

- **`.github/**`** — this repo's CI surface is Forgejo Actions (A-30; the shipped workflow is `.forgejo/workflows/ci.yml`). `t_38eed5e3` and `t_e4c740aa` were authored expecting GitHub Actions, and name `.github/workflows/container-image.yml`, `actionlint`, and `GITHUB_TOKEN`. **Decision (t_13738290):** publish from a `.forgejo/workflows/container-image.yml` job (C12) authenticated by a **CI-scoped registry secret**, keep the immutable-tag scheme (`sha-<shortsha>` + default-branch `latest`), and use the Forgejo runner's equivalent of `actionlint`. There is no `GITHUB_TOKEN` on this host and no application env var is added — C2's 13-var contract is untouched. If the owner actually wants GitHub Actions, that is a plan amendment by a planner card plus an Actions-enabled remote, decided *before* the card runs.
- **`deploy/charts/**`, `deploy/helm/**`, `Chart.yaml`** — `t_70f9e104` offers itself a Helm alternative "if the repo already uses Helm". It does not (verified: the tree at `6a47aeb` holds seven plain manifests under `deploy/k8s/` and no chart), so **Kustomize is this phase's rendering entrypoint** and a chart is out of scope. OOS-21's MVP wording is not this card's to edit; the point is only that no card should create an unmapped chart tree.
- **`rendered/**`, SBOM/attestation/provenance files, downloaded tool binaries, `*.tar` image exports** — CI artifacts only, never committed; the `.gitignore` entries they need are an O-3b delegate addition, not a new owned path.
- **a second image-build entrypoint** (`Containerfile`, `docker-compose.yml`, `Dockerfile.dev`) — the MVP ships exactly one `Dockerfile` (A-29); a variant needs a row and a reason first.

**Collision guidance for parallel cards** (audit §5 hotspots, made concrete):
1. The env-var list lives only in `internal/config/config.go` (C2). A card that "needs a new var" must change C2's contract in the plan first — never patch the file from another card.
2. The `Code` enum lives only in `internal/policy/types.go` (C5); C6/C8/C13 consume it.
3. `internal/web` files split cleanly: C8 owns everything in that directory **except** `web_test.go`/`fakes_test.go` (C13). The two never edit the same file. *(t_9b247143: the catch-all stays as the backstop, but every C8 file now has its own row — including `requests_test.go` and `testutil_test.go` — because O-4 forbids owning a path by inference alone.)*
4. `test/fixtures/` is written by C1 and read by C13 — C13 cards must not alter fixture content (a content change means the spike found something new → re-run C1's delta).
5. `docs/` files: C11 owns README/runbook; C1 owns the spike note; the audit + PRD + architecture note + this plan are frozen for implementation cards. *(Planning-phase notes are O-2 artefacts, owned by their authoring card.)*
6. **`go.mod`/`go.sum` are shared-by-rule, not shared-by-agreement (O-1):** pin set = C0 only; tidy bookkeeping = any card, with the no-pin-changed evidence block attached to its handoff. A reviewer who sees `go.sum` grow is looking at bookkeeping, not a dependency decision — the `pinset` diff is what settles it.
7. **`.forgejo/workflows/ci.yml` has one owner (C12) and one delegate author (Phase 0), per O-3** — no other component edits it, and Phase 0 writes nothing but the P0 skeleton.
8. **The kustomize tree has ONE layout author (t_13738290):** `deploy/k8s/base/**` and `deploy/k8s/overlays/**` are created by `t_70f9e104` on `feat/container-image` — that card's own acceptance criteria need a renderable `-k` tree for the new image. `t_e821ff9e` on `feat/kustomize-deploy` then *completes* the migration against that tree: delete the redundant bare `deploy/k8s/*.yaml`, add any environment `t_a506fae7`'s inventory proves exists, run the parity diff, update call sites. It must not author a second parallel base/overlay layout. Because both branches carry `deploy/**` C10 paths, **`feat/kustomize-deploy` branches from `main` only after the container-image PR merges**; if it must start earlier, it rebases onto the merged tree before its first `deploy/` commit. A rebase conflict inside a path you do not own is the *Conflict rule* (§Git & Single-PR Workflow): stop, comment `hotspot:`, escalate — never edit around it.
9. **One CI writer per branch, and CI notes stay in CI (t_13738290):** `t_38eed5e3` owns the publish pipeline's text (`.forgejo/workflows/container-image.yml`), `t_eb84c0e4` owns the validation job's text (a job inside `ci.yml`, extended not forked); both are C12 files, so what binds them is the branch order in rule 8, not a split of ownership. `t_38eed5e3`'s repo/registry settings documentation goes in its own workflow header comment — **not** appended to `deploy/README.md`, whose single writer this phase is `t_70f9e104` (both cards are `ready` on the same branch, so this is a live collision, not a theoretical one).
10. **`docs/PLAN.md` is edited by one planner card per phase (t_13738290).** A card that creates a path with no row does not add the row: it lists the path in completion metadata (`changed_files` + `new_paths`), finishes, and the planner card amends the map and re-runs O-4. That is what kept this section from being written twice — and `docs/PLAN.md` stayed a single-writer file throughout the MVP (rule 5's exception in `t_946a297e` was docs-only, `changed_files: 1`).

## Ordered Implementation Phases

Eight implementation phases (Phase *n* ⇔ gate **P*n***, numbered 1:1 with `docs/notes/verification-and-gates.md` §2) plus a final PR task. **Phase 0 is foundational and first: it creates the Go module, lint config and CI skeleton that make every verification command runnable, and this plan (shared contracts: config vars, `Code` enum, audit schema, file ownership) is the contract all later cards cite — nothing starts before P0 is green.** After Phase 0, Phases 1, 2 and 6 run in parallel (disjoint file sets, see the parallelism table). A phase's exit verification is its **gate**: binary — every box checked, or the phase fails and no successor starts.

**Owning profiles** (all exist on this Hermes host): `platform-engineer`, `backend`, `frontend`, `qa`, `security`, `reviewer`. Each phase below is one or more Kanban cards; one card = one component's files (single-writer, §File Ownership Map).

### Phase dependency graph

```
P0 scaffold+CI ─┬─► P1 spike ───────────────► P3 githubapp ─┐
                └─► P2 foundation (cfg/sess/policy/audit/rl) ┤
                                                              ├─► P4 web/orchestrator ─► P5 binary+deploy ─► P7 tests+CI ─► END-OF-BOARD GATES
                P6 docs (README/runbook) ──────────────────────────────────────────────┘
```

*(P1b CI-skeleton work lives inside Phase 0; CI E2E wiring is finished in Phase 7 — C12 spans both.)*

### Phase → work breakdown

### Phase 0 — Scaffold + CI skeleton

- **Owning profile:** `platform-engineer` — **Components:** C0 (+ C12 skeleton)
- **Target files:** `go.mod`, `go.sum`, `.gitignore`, `.golangci.yml`, `Makefile` (optional, A-48), `doc.go`, `doc_test.go` (D1, ratified), `.forgejo/workflows/ci.yml` — the last one **as C12's delegate under ownership rule O-3** (Phase 0 writes only the P0 skeleton; C12 owns the file and every later change)
- **Entry dependencies:** None — first phase. Entry artifact is this plan on `feat/mvp`.
- **Requirements:** REQ-21, REQ-23 (module + layout foundation); makes commands 1–7 and 12 runnable for every later phase.
- **Parallelism:** Nothing may precede it; after it, Phases 1, 2 and 6 start immediately.
- **Rollback:** Revert the scaffold commits (they are the only writes; zero application code exists yet). `origin/main` was never touched, so no environment rollback is possible or needed.

**Exit verification (gate P0, verbatim from `docs/notes/verification-and-gates.md` §2):**

**P0 — Scaffold + CI skeleton (C0, C12).** *Unblocks P1 and P2 (all parallel branches).*
- [ ] Command 2 `go build ./...` exits 0.
- [ ] Command 4 `go vet ./...` exits 0.
- [ ] Command 7 `go test -race ./...` exits 0 (an empty suite passes; the point is the command *runs*).
- [ ] Command 3 `gofmt -l .` prints nothing.
- [ ] Command 5 `golangci-lint run` exits 0 (`.golangci.yml` present).
- [ ] `go.mod` declares module `forgejo.tailf3731.ts.net/gigawhat/autopen`, `go 1.27`, and pins `google/go-github`, `shurcooL/githubv4`, `golang.org/x/time`, `prometheus/client_golang` (A-36). The pinned `x/time` release **exposes `rate.Limiter.Tokens()`** for the non-consuming check, or the scaffold card records the delta (A-38 constraint) — no silent library swap.
- [ ] `.forgejo/workflows/ci.yml` exists and a CI run on push is **green**; **runner availability verified** (A-30). *(This commit is delegate authorship of a C12-owned file — rule O-3; the card may not add more than the P0 skeleton.)*
- [ ] **Map completeness (rule O-4):** every path this phase creates is covered by a File Ownership Map row or an O-1…O-3 rule — planning artefacts included. Run the check in O-4 before declaring P0 green; the planner closes any miss in the plan, in a separate `docs:` commit, rather than passing a card for a path the plan never listed.
- **FAIL if** any of the above is not met. P0 is a hard prerequisite — no later phase starts on a red P0.

### Phase 1 — GitHub API spike

- **Owning profile:** `backend` — **Components:** C1
- **Target files:** `docs/notes/spike-github-api.md`, `test/fixtures/*.json` — **no production code** (A-50)
- **Entry dependencies:** Phase 0 (git + CI for recording results; needs real GitHub credentials).
- **Requirements:** REQ-55; resolves the fact-sides of A-1..A-6 and feeds C4 (query shapes) and C13 (fixtures).
- **Parallelism:** Parallel-safe with Phases 2 and 6 — writes only `docs/notes/` and `test/`.
- **Rollback:** Revert the commit (docs + fixtures only), re-run the spike. If A-2 fails: escalate to the PRD owner; C4's approval work stops — everything else proceeds (see §Open Questions & Assumptions → Blocking rule for cards).

**Exit verification (gate P1, verbatim from `docs/notes/verification-and-gates.md` §2):**

**P1 — GitHub API spike (C1).** *Depends P0. Unblocks P3.* (Critical path — the PRD-mandated spike, REQ-55.)
- [ ] `docs/notes/spike-github-api.md` exists and records a **pass/fail + evidence** for each of the six verifications: A-1 (OAuth web-flow endpoints), **A-2 (App `APPROVE` satisfies required-review protection/rulesets)** , A-3 (GraphQL `installation` field shape), A-4 (collaborator-role query shape), A-5 (App review author identity), A-6 (App permission matrix).
- [ ] `test/fixtures/*.json` exist — captured real GitHub responses, at minimum: installation lookup (found **and** not-found), collaborator/permission result, App-authored review list, approve response, PR fetch.
- [ ] The **A-2 premise result is recorded**; if App approval does **not** satisfy required reviews, the spike **escalates to the PRD owner before C4's approval work starts** (audit §5) — everything else proceeds.
- [ ] **No production code added** — spike code lives in a throwaway module outside the repo (A-50); only the note + fixtures land.
- **FAIL if** any of A-1..A-6 is unrecorded, or A-2 fails without an owner escalation.

### Phase 2 — Foundation packages

- **Owning profile:** `backend` — **Components:** C2, C3, C5, C6, C7
- **Target files:** `internal/config/`, `internal/session/`, `internal/policy/`, `internal/audit/`, `internal/ratelimit/` (each card owns exactly one package dir)
- **Entry dependencies:** Phase 0 only — **not** Phase 1: the contracts are already pinned in this doc; policy consumes abstract levels (A-4).
- **Requirements:** REQ-4, 9, 10, 11, 13, 14, 15, 16, 18, 19, 20, 22, 24, 27, 28 (semantics), 30, 32 (walk order), 36, 37, 39 (C7 side), 41, 43, 52.
- **Parallelism:** **Five parallel-safe sub-cards** — the five package dirs are disjoint and, by the dependency rule, import nothing from each other (except audit→policy). Hotspot rule: env vars change only via C2's card, codes only via C5's `types.go`.
- **Rollback:** Per-package `git revert`: no other package imports session/policy/audit/ratelimit internals except web (Phase 4, not started) and audit→policy. Reverting one package never breaks another P2 package's tests.

**Exit verification (gate P2, verbatim from `docs/notes/verification-and-gates.md` §2):**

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

### Phase 3 — GitHub integration

- **Owning profile:** `backend` — **Components:** C4
- **Target files:** `internal/githubapp/` (client, oauth, install, pr, permission, reviews, app)
- **Entry dependencies:** Phase 1 (spike-pinned shapes) + C2 `config` (the only internal import C4 may take — dependency rule). The remaining Phase 2 packages are **not** build-order entry deps: C5's contracts are consumed by reading this doc, and C4 must not import `policy` (review t_d831c1dd aligns this line with the board edges `t_c6a98521` ← `t_1ca626ae`, `t_193590b8`).
- **Requirements:** REQ-2, 7, 20, 25, 26, 27, 28 (query), 29, 31, 33, 40.
- **Parallelism:** Off the parallel track once Phase 4 exists — Phase 4 cannot start without it. Safe against Phases 2/6: disjoint dirs.
- **Rollback:** Revert the `internal/githubapp/` commits. Consumers are Phase 4/7 only, so reverting re-blocks them but cannot corrupt built packages (dependency rule: nothing else imports it except web).

**Exit verification (gate P3, verbatim from `docs/notes/verification-and-gates.md` §2):**

**P3 — GitHub integration: `internal/githubapp` (C4).** *Depends P1 + P2. Unblocks P4.* (Critical path.)
- [ ] Command 7 restricted exits 0: `go test -race ./internal/githubapp/` (unit against a base-URL / test PEM, A-51).
- [ ] Every C4 exported signature exists **verbatim** per §Interfaces / APIs → package contracts (C4) (`New`, `AppJWT`, `AppSlug`, `ExchangeCode`, `VerifyUser`, `InstallationToken`, `InstallationID`, `FetchPR`, `CheckWriteAccess`, `ListAppReviews`, `Approve`, `BuildReviewBody`, `ReviewMarkerLine`, `APIError`, `ErrTokenInvalid`, `ErrLookupTruncated`).
- [ ] `InstallationID` returns `found=false, err=nil` for **both** null and repo-not-visible (no repo-existence leakage, REQ-26/A-3).
- [ ] `CheckWriteAccess` loops `hasNextPage` at 100/page with the **10-page cap** → `ErrLookupTruncated` (A-12/A-28).
- [ ] `VerifyUser` uses the 60 s cache **keyed by `SHA-256(token)`** (never the raw token, A-25/REQ-7); 401 → `ErrTokenInvalid` (REQ-38).
- [ ] `Approve` sends `commit_id` = the step-4 `head.sha` (A-17); `BuildReviewBody` output matches the **exact A-14 template** including the `🚨 break-glass approval via autopen` marker line (asserted verbatim, A-52).
- [ ] `internal/githubapp` does **not** import `internal/policy` (dependency rule, architecture).
- [ ] Commands 3 and 5 clean.
- **FAIL if** any signature deviates, the marker/body is not verbatim, or a dependency-rule import appears.

### Phase 4 — Web orchestrator

- **Owning profile:** `frontend` — **Components:** C8
- **Target files:** `internal/web/` — everything except `web_test.go`/`fakes_test.go` (those are C13, collision rule 3)
- **Entry dependencies:** Phases 2 + 3.
- **Requirements:** REQ-1, 2, 3, 5, 6, 8, 9, 12, 21, 22, 23, 32, 33, 34, 35, 38, 39, 42, 44, 45.
- **Parallelism:** Single card recommended (one directory, one writer). Runs serially on the critical path; only Phase 6 (docs) may overlap it.
- **Rollback:** Revert `internal/web/` commits. C2/C3/C4/C5/C6/C7 are untouched (web is the only importer), so foundation stays green and reusable.

**Exit verification (gate P4, verbatim from `docs/notes/verification-and-gates.md` §2):**

**P4 — Web / orchestrator: `internal/web` (C8).** *Depends P2 + P3. Unblocks P5, P7.* (Critical path.)
- [ ] Command 2 exits 0 and command 7 restricted exits 0: `go test -race ./internal/web/` (unit: `parse_test.go` REQ-52 tables, `home_test.go`, `oauth_test.go`, `requests_test.go`, on the `testutil_test.go` harness).
- [ ] Route table matches the HTTP table **exactly** (GET `/`, GET `/login/callback`, POST `/requests`, POST `/logout`, GET `/healthz`, GET `/readyz`, GET `/metrics`, GET `/static/style.css`).
- [ ] Middleware order is the pinned chain: request-id → security headers → metrics (architecture).
- [ ] `POST /requests` follows the **10-step lifecycle table** (REQ-32) with the 25 s per-request deadline (A-18) and emits **exactly one audit event** on every terminal path **except** the three no-audit cases (no-session 302, CSRF 403, `/login/callback` pages) (A-11/REQ-19).
- [ ] HTTP **status mapping matches A-40**: no-session 302 · CSRF 403 · `INVALID_REQUEST` 400 (form re-render) · `RATE_LIMITED` 429 + `Retry-After` · all other denials + `ERROR` → 200 · success 200.
- [ ] **Security headers present on every response** (CSP / `nosniff` / `no-referrer`, A-33); **no inline script or style** in any template.
- [ ] `/healthz` → 200 `ok` · `/readyz` → 200 `ready` iff config valid + key parsed + not shutting down, **no GitHub calls** (A-23/OOS-24) · `/metrics` returns the three pinned metrics (A-46).
- [ ] Commands 3 and 5 clean.
- **FAIL if** route/status/header contracts deviate or the audit-one-per-path invariant is broken.

### Phase 5 — Binary + deployment

- **Owning profile:** `platform-engineer` — **Components:** C9, C10
- **Target files:** `cmd/autopen/main.go`, `Dockerfile`, `deploy/k8s/*.yaml` (7 manifests, placeholder convention)
- **Entry dependencies:** Phase 4.
- **Requirements:** REQ-1, 35 (Ingress), 41, 42 (TLS), 44, 45, 46, 47, 48, 49.
- **Parallelism:** Safe against Phase 6 (docs dirs disjoint); Phase 7's E2E needs its binary.
- **Rollback:** Revert the commits. Nothing was ever deployed (no registry push, OOS-22). If a cluster deployment already happened during soak: `kubectl rollout undo deployment/autopen -n __NAMESPACE__` + re-apply the prior manifest revision; audit history is unaffected by any rollback (append-only, pipeline-owned, REQ-16).

**Exit verification (gate P5, verbatim from `docs/notes/verification-and-gates.md` §2):**

**P5 — Binary + deployment: `cmd/autopen` (C9) + `Dockerfile` + k8s (C10).** *Depends P4. Unblocks P7-E2E, the QA gate, P6.*
- [ ] `go build -o /tmp/autopen ./cmd/autopen` exits 0.
- [ ] With **valid** config the binary serves: `/healthz` → 200 `ok`; `/readyz` → 200 `ready`; `/metrics` → Prometheus text with the 3 metrics; unauthenticated `/` → 302 to `{web}/login/oauth/authorize`.
- [ ] With **invalid** config the binary **fails fast** (non-zero exit, clear message): missing required var / bad `SESSION_KEY` / unparseable PEM (REQ-41/43).
- [ ] **Graceful shutdown**: on `SIGTERM` in-flight requests drain within the 25 s timeout and the process exits cleanly (REQ-46/A-27).
- [ ] Command 10 `docker build -t autopen:dev .` succeeds (multi-stage, distroless-nonroot, `CGO_ENABLED=0`, port 8080) (A-29). **No registry push** (OOS-22).
- [ ] Command 11 `kubectl apply --dry-run=client -f deploy/k8s/` succeeds — 7 manifests, valid YAML, `__UPPER_SNAKE_PLACEHOLDER__` convention (A-47/A-27/A-28).
- [ ] Commands 3 and 5 clean.
- **FAIL if** the binary won't start cleanly, probes/metrics are wrong, the image won't build, or any manifest is invalid.

### Phase 6 — Documentation

- **Owning profile:** `platform-engineer` — **Components:** C11
- **Target files:** `README.md` (replaces stub), `docs/runbook.md`
- **Entry dependencies:** Phase 2 (the runbook documents the pinned contracts, not the code).
- **Requirements:** REQ-8, 16, 40, 48, 49, 50, 51.
- **Parallelism:** **Fully parallel with Phases 3–5** — touches only root README + `docs/`. May still run during Phases 3–5.
- **Rollback:** Plain `git revert` (docs only; zero code impact).

**Exit verification (gate P6, verbatim from `docs/notes/verification-and-gates.md` §2):**

**P6 — Documentation: `README.md` + `docs/runbook.md` (C11).** *Depends P2 (runbook content needs the pinned contracts). Unblocks the QA gate.*
- [ ] `README.md` is a **real** doc (not the stub): what/why, quickstart (install the App → submit a request → where the logs go), link to the runbook, and a note on the `prometheus/client_golang` dependency (REQ-50).
- [ ] `docs/runbook.md` exists and covers **all** of: GitHub App creation (permission matrix A-6, callback-URL registration, client-secret handling), installation, k8s deployment **including the placeholder table**, the code-owner caveat (REQ-8 static text A-22), log-pipeline **retention ≥ 13 months + immutability + HA** (REQ-16/49, R7), GHES via `GITHUB_API_BASE` (A-16), and the drain/PDB note (A-28).
- [ ] **No frozen file changed**: `LICENSE`, `AGENTS.md`, `docs/PRD.md`, `docs/notes/mvp-scope-audit.md` (architecture File-Ownership "frozen" list; `docs/PLAN.md` is likewise planner-owned — cards cite it, never edit it).
- **FAIL if** any required runbook topic is missing or a frozen file was touched.

### Phase 7 — Test suite + CI wiring

- **Owning profile:** `qa` — **Components:** C13, C12 (E2E job)
- **Target files:** `internal/web/web_test.go`, `internal/web/fakes_test.go`, `e2e/e2e_test.go`, `.forgejo/workflows/ci.yml` (E2E job only)
- **Entry dependencies:** Phases 4 + 5 (built stack) and Phase 1 (`test/fixtures/`, read-only — collision rule 4).
- **Requirements:** REQ-17, 52 (consumer), 53, 54.
- **Parallelism:** Runs alone on the critical path; the three end-of-board gates start the moment P7 is green.
- **Rollback:** Revert test/workflow commits. Tests are additive — production code is untouched; if a test exposes a contract bug, the fix goes to the owning component's card (Gate B4), not into C13.

**Exit verification (gate P7, verbatim from `docs/notes/verification-and-gates.md` §2):**

**P7 — Test suite: integration + E2E + CI wiring (C12, C13).** *Depends P4/P5 + C1 fixtures. Unblocks the end-of-board gates.* (Critical path terminus.)
- [ ] Command 8 `go test -race ./internal/web/` exits 0 — C13's full-stack integration asserts the **exact approval call** and the **exact audit JSON for every one of the 10 outcome codes** (REQ-53).
- [ ] The **no-secrets-in-logs** assertion passes across all 10 codes **plus** the login / cancel / revoked flows (A-32).
- [ ] The **security regression set** passes: CSRF token, cookie flags, OAuth `state` (REQ-53).
- [ ] Command 9 `go test -race ./e2e/` is **green when secrets are present** (a real review appears; a non-writer is denied) and a **clean skip otherwise** (gated, A-31/REQ-54).
- [ ] The CI workflow runs commands 2, 4, 7, 5 **green**, with the E2E job (9) gated on secrets presence (REQ-54).
- [ ] Commands 3 and 5 clean across the tree.
- **FAIL if** any outcome code lacks an exact-value assertion, the no-secrets assertion fails, or a required security regression is missing.

### End-of-board gate lanes (after Phase 7)

Three independent lanes run in parallel with **no new code**: Gate A — end-to-end QA (`qa`), Gate B — code review (`reviewer`), Gate C — security review (`security`). Criteria are binary, item-by-item, in §Gate Criteria. **Entry:** gate P7 green. **Exit:** all three verdicts PASS. **Rollback:** a failed item is a rework card routed to the owning phase's component; the fix re-runs that phase's gate and then the failed end-gate. The board is not shippable while any lane is red.

### Phase F — Final: verify `feat/mvp` and open the ONE pull request

- **Owning profile:** `platform-engineer` — one card, the terminal card of the board.
- **Entry dependencies:** blocked by **every** implementation card (Phases 0–7) **and** Gate A (qa) **and** Gate B (reviewer) **and** Gate C (security) — all PASS, all evidence recorded on the board.
- **Goal:** verify the whole branch against `main` with the exact commands in §Git & Single-PR Workflow, then open the single PR `feat/mvp` → `main` with the change summary and test results. **No application changes** — any defect found here is a rework card, never a drive-by fix.
- **Exit verification:** the final-verification block in §Git & Single-PR Workflow run verbatim at the PR-open commit; PR body contains change summary + test results + Gate A/B/C evidence links + the pending owner acks (A-1, A-2, A-11).
- **Rollback:** closing the PR discards nothing — `main` was never touched; `feat/mvp` remains for a later retry. There is no other branch, no other PR, and no partial merge to unwind.

### Critical-path note

**Critical path: Phase 0 → Phase 1 (spike) → Phase 3 (githubapp) → Phase 4 (web) → Phase 5 (binary+deploy) → Phase 7 (test suite) → end-of-board gates → Phase F.** Any slip on these eight cards slips the MVP — they are the approver's dependency chain the audit identified (§5), and the spike's A-2 premise check sits on it deliberately (the PRD's own de-risking mechanism, REQ-55). **Off-path (real slack):** Phase 2's five package cards, Phase 6 (docs) and the owner-ack collection can absorb delay without moving the end date; do not spend them. Buffering rule for the orchestrator: keep one project-level buffer at the end of the board (≈20% of the estimate, held before Phase F), never per-task padding.

### Parallelism map (disjoint file ownership verified against §File Ownership Map)

| After P0 | Phase 1 | Phase 2 | Phase 6 | Conflict? |
|---|---|---|---|---|
| Phase 1 writes | `docs/notes/spike*`, `test/` | — | — | disjoint |
| Phase 2 writes | — | `internal/{config,session,policy,audit,ratelimit}` | — | disjoint |
| Phase 6 writes | — | — | `README.md`, `docs/runbook.md` | disjoint |

Later: Phase 4 ∥ Phase 6 (dirs disjoint); Phase 5 ∥ Phase 6. Inside Phase 2 the five package cards are mutually disjoint; inside `internal/web` C8 and C13 never share a file (collision rule 3). Hotspot single-writers: env-var list = `internal/config` (C2), `Code` enum = `internal/policy/types.go` (C5) — other cards cite them, never edit them.

### Requirement → phase coverage (all 55)

Derived mechanically from the §Architecture traceability table: each REQ's components map to phases (C0→Phase 0, C1→1, C2/C3/C5/C6/C7→2, C4→3, C8→4, C9/C10→5, C11→6, C12→0+7, C13→7). Every REQ has ≥ 1 phase; every phase carries ≥ 1 requirement; Phase F verifies and ships (no new REQs).

| REQ | Components | Phase(s) |
|---|---|---|
| REQ-1 | C9, C10 | Phase 5 |
| REQ-2 | C3, C4, C8, C2, C10 | Phase 2, Phase 3, Phase 4, Phase 5 |
| REQ-3 | C8 | Phase 4 |
| REQ-4 | C5, C2, C8 | Phase 2, Phase 4 |
| REQ-5 | C8, C4 | Phase 3, Phase 4 |
| REQ-6 | C4, C8 | Phase 3, Phase 4 |
| REQ-7 | C4, C3, C8 | Phase 2, Phase 3, Phase 4 |
| REQ-8 | C8, C11 | Phase 4, Phase 6 |
| REQ-9 | C5, C6, C8, C13 | Phase 2, Phase 4, Phase 7 |
| REQ-10 | C5, C6 | Phase 2 |
| REQ-11 | C5, C4, C8, C6 | Phase 2, Phase 3, Phase 4 |
| REQ-12 | C4, C8, C6 | Phase 2, Phase 3, Phase 4 |
| REQ-13 | C5, C4 | Phase 2, Phase 3 |
| REQ-14 | C6, C8, C11 | Phase 2, Phase 4, Phase 6 |
| REQ-15 | C6, C4 | Phase 2, Phase 3 |
| REQ-16 | C6, C11 | Phase 2, Phase 6 |
| REQ-17 | C13, C12, C6 | Phase 0, Phase 2, Phase 7 |
| REQ-18 | C9, C8, C6, C2 | Phase 2, Phase 4, Phase 5 |
| REQ-19 | C6 | Phase 2 |
| REQ-20 | C6, C8 | Phase 2, Phase 4 |
| REQ-21 | C0, C8 | Phase 0, Phase 4 |
| REQ-22 | C7, C4 | Phase 2, Phase 3 |
| REQ-23 | C0–C8 | Phase 0, Phase 1, Phase 2, Phase 3, Phase 4 |
| REQ-24 | C5 | Phase 2 |
| REQ-25 | C4, C2 | Phase 2, Phase 3 |
| REQ-26 | C4, C5, C8, C1 | Phase 1, Phase 2, Phase 3, Phase 4 |
| REQ-27 | C5, C4, C2 | Phase 2, Phase 3 |
| REQ-28 | C4, C5, C2, C1 | Phase 1, Phase 2, Phase 3 |
| REQ-29 | C4, C5, C1, C8 | Phase 1, Phase 2, Phase 3, Phase 4 |
| REQ-30 | C7, C5, C2 | Phase 2 |
| REQ-31 | C4, C8, C6 | Phase 2, Phase 3, Phase 4 |
| REQ-32 | C8, C5 | Phase 2, Phase 4 |
| REQ-33 | C4, C8, C6 | Phase 2, Phase 3, Phase 4 |
| REQ-34 | C8, C7 | Phase 2, Phase 4 |
| REQ-35 | C8, C10 | Phase 4, Phase 5 |
| REQ-36 | C3 | Phase 2 |
| REQ-37 | C3, C8 | Phase 2, Phase 4 |
| REQ-38 | C8, C3, C4 | Phase 2, Phase 3, Phase 4 |
| REQ-39 | C7, C8 | Phase 2, Phase 4 |
| REQ-40 | C4, C11, C2 | Phase 2, Phase 3, Phase 6 |
| REQ-41 | C2, C10, C9 | Phase 2, Phase 5 |
| REQ-42 | C8, C10 | Phase 4, Phase 5 |
| REQ-43 | C2, C10 | Phase 2, Phase 5 |
| REQ-44 | C8, C10 | Phase 4, Phase 5 |
| REQ-45 | C8, C10 | Phase 4, Phase 5 |
| REQ-46 | C9 | Phase 5 |
| REQ-47 | C10 | Phase 5 |
| REQ-48 | C10, C11 | Phase 5, Phase 6 |
| REQ-49 | C11, C10 | Phase 5, Phase 6 |
| REQ-50 | C11 | Phase 6 |
| REQ-51 | C11 | Phase 6 |
| REQ-52 | C5, C8, C2, C13 | Phase 2, Phase 4, Phase 7 |
| REQ-53 | C13, C12, C1 | Phase 0, Phase 1, Phase 7 |
| REQ-54 | C13, C12 | Phase 0, Phase 7 |
| REQ-55 | C1 → C4, C13 | Phase 1, Phase 3, Phase 7 |

## Verification Strategy

Two rules govern verification. **(1) The command set below is the single source of truth for gate commands** — phase gates and end-of-board gates cite commands by their number, never restate them. **(2) The repo is pre-scaffold today, so nothing is runnable yet**: that is exactly why Phase 0 exists and why P0 is a hard prerequisite for every other phase. Per-phase exit verification is embedded in each phase above (gates P0..P7, verbatim); the three end-of-board gates follow in §Gate Criteria; §MVP Test Matrix maps every PRD journey to unit/integration/e2e + REQ IDs. All three blocks are carried from `docs/notes/verification-and-gates.md` unchanged.

### Command set (exact — numbers are canonical)

The repo is **pre-scaffold**: no `go.mod`, no source, no tests, no CI (audit §4). The commands below are the exact set for this repo. Every one is either **runnable today** or **explicitly flagged with the setup task that makes it runnable**. `gofmt` is the only command runnable today, and it passes trivially (no `.go` files yet). The AGENTS.md commands (`go build ./...`, `go test ./...`, `golangci-lint run`) **cannot run yet** and are gated on the scaffold (C0).

| # | Purpose | Exact command | Runnable today? | Setup task that makes it runnable | Notes |
|---|---|---|---|---|---|
| 1 | Install dependencies | `go mod download` | **NO** | **C0** (creates `go.mod`/`go.sum`) | After C0. `go mod tidy` is a dev convenience, **not** a gate — but its output in `go.mod`/`go.sum` is sanctioned **bookkeeping** for any card, distinct from a pin change, which stays C0-only (File Ownership Map rule O-1). |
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

### Current repository state (dry check — what "not runnable" means)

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

**Consequence:** no gate in this document is executable until **C0 (scaffold)** lands. C0 is therefore the first phase and a hard prerequisite for every other phase; the phase gates P0..P7 are embedded in §Ordered Implementation Phases.

## Gate Criteria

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
| B4 | **Single-writer file ownership respected** — no card modified a file owned by another component, **judged against the File Ownership Map together with rules O-1…O-4** (hotspots `internal/config` + `internal/policy/types.go`). Not a violation: `go.mod`/`go.sum` tidy bookkeeping whose **pin-set diff is unchanged** (O-1), the Phase-0 CI skeleton authored as C12's delegate (O-3), and planning artefacts owned by their authoring planning card (O-2). **A card touching `go.mod`/`go.sum` without O-1 evidence is a B4 fail on the evidence, not on the touch.** | the diff, cross-checked to the map **and O-1…O-4**; the card's `pinset` evidence block for any `go.mod`/`go.sum` edit |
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
| C12 | **Ingress routes only the public UI allowlist** (`/`, `/login/callback`, `/requests`, `/logout`, `/static/style.css`, each `pathType: Exact`; no `/` Prefix catch-all, no `defaultBackend`) with TLS; `/metrics`, `/healthz`, `/readyz` have no ingress rule and are reachable in-cluster only, **never** publicly — the edge answers 404 (A-47/A-23) | `deploy/k8s/ingress.yaml` |
| **Verdict** | **PASS iff C1–C12 all pass.** A single secret-in-logs finding (C1) is an automatic, blocking FAIL. | |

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

## Coding Standards

The block below is **copy-paste ready** for every coding task card's acceptance criteria. Paste the whole "Every coding task must satisfy" list; the two **Mandatory** items are non-negotiable.

> **Every coding task must satisfy:**
>
> 1. **Comments only when strictly necessary** — a non-obvious invariant, an edge case, or *why* a workaround exists. **Never narrate what the code does.** Keep comments short and concise. *(Mandatory.)*
> 2. **No task may be marked complete with failing tests, lint errors, or a broken build.** Before completing a card, commands 2 (`go build ./...`), 4 (`go vet ./...`), 5 (`golangci-lint run`), 7 (`go test -race ./...`) and 3 (`gofmt -l .` must print nothing) must all be green for the packages you touched. *(Mandatory.)*
> 3. **License header** on every new or changed `.go` file: `// Copyright 2026 The autopen Authors` followed by `// SPDX-License-Identifier: Apache-2.0` (A-34).
> 4. **Conventional Commits**: `<type>: <imperative summary>` with type ∈ `feat, fix, docs, refactor, test, chore, ci`; summary ≤ 72 characters; body only for non-obvious changes (AGENTS.md).
> 5. **`internal/policy` stays a pure function** — stdlib-only imports, no I/O. It is the table-tested core (REQ-24, AGENTS.md invariant).
> 6. **Single-writer ownership**: modify only the files your card owns (architecture File Ownership Map **as read with its rules O-1…O-4**). To add an env var, change `internal/config`'s contract in the plan first; to add a `Code`, change `internal/policy/types.go` — never patch another component's file. Two sanctioned cases are **not** violations: `go mod tidy`/`go mod download` bookkeeping in `go.mod`/`go.sum` for your own sanctioned imports, provided you attach O-1's **no-pin-changed** evidence block and it prints `PIN SET UNCHANGED` (O-1); and, on the scaffold card only, the C12-owned CI skeleton (O-3). Planning artefacts (`docs/PLAN.md`, `docs/notes/*.md`) stay frozen for you (O-2).
> 7. **Dependency rule**: respect the pinned import fan-out (architecture). No import cycles; no package imports another's test files; no test file defines production behavior.
> 8. **No scope creep**: do not implement any OOS-1..OOS-25 item; a new dependency beyond the architecture Key-Dependencies table is a docs change first.
>
> **Verify with** (from the repo root, once the Go module exists): `go build ./... && go vet ./... && golangci-lint run && go test -race ./...` — all must exit 0, and `gofmt -l .` must print nothing.

## Git & Single-PR Workflow

**The rules, stated unambiguously:**

1. **One shared branch: `feat/mvp`.** Every MVP task — implementation, tests, docs, CI, gate fixes — lands on `feat/mvp` and nowhere else. It was created from `main` at `00844c8` and is the **only** MVP branch that matters.
2. **No card creates any other long-lived branch.** A card may work on a throwaway `wt/<task-id>` worktree branch (the Kanban dispatcher default), but its *finished state* must be on `feat/mvp` before the card completes.
3. **Clean atomic commits, Conventional Commits only**: `<type>: <imperative summary>` ≤ 72 chars, type ∈ `feat, fix, docs, refactor, test, chore, ci`; one logical change per commit; every commit individually passes the Coding-Standards checks for the files it touches.
4. **`feat/mvp` history stays linear.** Integrate by rebase + `--ff-only` merge (commands below) — never merge-commits into `feat/mvp`, so Gate B1's commit log stays clean.
5. **NO intermediate PRs. None. Not for review, not for the spike, not for docs.** Review happens on the board (Gates A/B/C), not via draft PRs. Pushing MVP branches to `origin` before Phase F is forbidden — with exactly ONE ratified exception (deviation D2, review t_d831c1dd): a card whose gate requires a green CI run may fast-forward-push the shared `feat/mvp` branch itself (no PR, no new branch, `main` untouched), so Forgejo Actions can run; Phase F then re-pushes the same branch. No other branch may reach `origin` before Phase F.
6. **`main` is frozen** for the whole MVP; the ONLY thing that ever moves `main` is the merge of the final PR, decided by the human owner after Phase F. *Known env gap (review t_d831c1dd):* `origin/main` still sits at `2909725` and lacks the local `f4ab809 prd` commit — the human owner should push `main` once when granting bot repo access, so Phase F's `origin/main...feat/mvp` range matches `main...feat/mvp`.
7. **Exactly one PR, opened by one task:** Phase F, blocked by all implementation + QA + review + security cards, verifies `feat/mvp` against `main` and opens the single pull request `feat/mvp` → `main` with the change summary and test results in the body.

**Canonical clone & integration point** (single-host reality):

```sh
MAIN=/Users/jkeife/go/src/forgejo.tailf3731.ts.net/gigawhat/autopen
git -C "$MAIN" worktree list               # the row on [feat/mvp] is the integration point
# current holder: $MAIN/.worktrees/t_a138ea56 — a card that must touch feat/mvp directly
# (integration merges, Phase F) works there; everyone else stays on wt/<task-id>.
```

**Per-card loop (every implementation/QA/docs card):**

```sh
# 1. Start from the current shared branch
git -C "$MAIN" worktree add "$MAIN/.worktrees/<task-id>" -b wt/<task-id> feat/mvp
cd "$MAIN/.worktrees/<task-id>"

# 2. Commit atomically as you go (files ONLY owned by your card, per File Ownership Map)
git add <paths>
git commit -m "feat: <imperative summary ≤72 chars>"

# 3. Sync with main (expected no-op — main is frozen during MVP)
git fetch origin main
git log --oneline feat/mvp..origin/main    # MUST print nothing; if it does, go to the coordination case

# 3b. Coordination case ONLY (main moved; exactly one rebaser at a time, run it FROM the
#     worktree that has feat/mvp checked out — never check the branch out elsewhere):
cd <feat/mvp-worktree> && git rebase origin/main   # then re-verify gates; announce on the board before/after

# 4. Re-run your phase's gate commands against the merged tree (commands 2,3,4,5,7 for your packages)
go build ./... && go vet ./... && golangci-lint run && go test -race ./...
gofmt -l .                                 # must print nothing

# 5. Integrate into the shared branch (linear history)
git rebase feat/mvp wt/<task-id>           # replay your commits on the current feat/mvp tip
git -C <feat/mvp-worktree> merge --ff-only wt/<task-id>
```

**Conflict rule:** a rebase conflict inside a file your card does not own means an ownership violation happened — stop, comment `hotspot: <path>` on the card, and let the orchestrator decompose before retrying. Never edit around it.

**Phase F — final verification and the single PR (exact commands):**

```sh
cd <feat/mvp worktree>
git fetch origin
git status --porcelain                          # MUST be empty
git log --oneline origin/main..feat/mvp         # full change list -> PR body "Change summary"
git diff --stat origin/main...feat/mvp          # per-file summary  -> PR body
git log origin/main..feat/mvp --format='%s' | awk 'length($0)>72 {print "LONG: " $0}'   # B1 must print nothing

# Complete verification of feat/mvp against main (commands 2,4,5,7,3,8,9,10,11)
go build ./...
go vet ./...
golangci-lint run
go test -race ./...
gofmt -l .
go test -race ./internal/web/
go test -race ./e2e/                            # green if CI secrets present; clean skip otherwise (A-31)
docker build -t autopen:dev .
kubectl apply --dry-run=client -f deploy/k8s/
git diff origin/main...feat/mvp                 # the exact diff the PR reviewer will see

# Publish the ONE PR
git push -u origin feat/mvp
```

Then open **the single pull request** `feat/mvp` → `main` on Forgejo (`gigawhat/autopen`, `ssh://git@forgejo.tailf3731.ts.net/gigawhat/autopen.git`) via the web UI or the Forgejo API, with:

- **Title:** `feat: autopen MVP v0.1 — break-glass GitHub PR approval`
- **Body:** the change summary (`git log --oneline` + `git diff --stat` output above), the **test results** (each verification command's outcome, including the gated-E2E status and Gate A/B/C evidence), the pending owner acks (A-1, A-2, A-11), and a pointer to `docs/PLAN.md` as the contract of record.
- **After opening:** fixes from human review land as more commits on `feat/mvp` + `git push origin feat/mvp` — the same PR updates. A second PR is never opened; if the PR is ever closed unmerged, reopening the *same* base comparison is the only path forward.

**Rollback at the project level:** because `main` is frozen and `feat/mvp` is local until Phase F pushes it, the entire MVP is abandoned safely by deleting the branch (`git -C "$MAIN" branch -D feat/mvp` + `git push origin --delete feat/mvp` if pushed). Post-deployment rollback is `kubectl rollout undo` (see Phase 5); audit history never participates in a rollback — events are append-only in the log pipeline (REQ-16).

## SOURCES

- `/Users/jkeife/go/src/forgejo.tailf3731.ts.net/gigawhat/autopen/.worktrees/t_52c1b823/docs/notes/mvp-scope-audit.md` (`feat/mvp` 00844c8, task t_7d662bfd) — the 55 REQ tables, 25 OOS table, A-1..A-36 with BLOCKING/NON-BLOCKING tags, repo inventory, critical-path and hotspot analysis; merged verbatim into §MVP Scope and §Open Questions & Assumptions.
- `.../docs/notes/architecture-and-contracts.md` (`feat/mvp` 1918d60, task t_a138ea56) — components C0..C13, dependency rule, lifecycle table, package contracts, REQ→component traceability, Data Model, Interfaces / APIs, Key Dependencies, File Ownership Map, Scope Guard, A-37..A-52; merged verbatim into the five architecture sections (plus one added ownership row for this doc).
- `.../docs/notes/verification-and-gates.md` (`feat/mvp` a830b2a, task t_7de1cc12) — the numbered 12-command set, dry check, phase gates P0..P7 (embedded as each phase's exit verification), Gate A/B/C criteria, MVP Test Matrix J1..J14, Coding Standards block; merged verbatim into §Ordered Implementation Phases, §Verification Strategy, §Gate Criteria, §MVP Test Matrix and §Coding Standards.
- `.../docs/PRD.md` (f4ab809, Draft v2) — upstream source of truth for every REQ/OOS/decision; unchanged and frozen during MVP work.
- `.../AGENTS.md` (f4ab809) — module path, package layout, build/test/lint commands, Conventional Commits, license-header rule; the basis of §Coding Standards and the command set.
- `git log` on `feat/mvp` at 2026-12-10 (`00844c8` → `1918d60` → `a830b2a` → this commit) — branch state the §Git & Single-PR Workflow section codifies; profile list from `hermes profile list` (backend, frontend, platform-engineer, qa, reviewer, security all exist) grounding the phase owners.
- Planner-authored in this pass: §Ordered Implementation Phases metadata (owners, entry deps, parallelism, rollback), Phase F definition, critical-path + parallelism notes, requirement→phase coverage table, §Git & Single-PR Workflow, and the dispositions above.
- `/Users/jkeife/.hermes/kanban/boards/autopen/workspaces/t_9f7d5e1b/02-analysis/02-boundary-dependency-review.md` (Gate B, t_9f7d5e1b, reviewed `feat/mvp` 77a26ef→32b8665) — Notes A–D: the commit-by-commit B4 ownership cross-check, the `go.mod`/`go.sum` bookkeeping analysis (pin set byte-identical C0→tip) and the unlisted planning-artefact paths. Source of rules **O-1** (pin set vs tidy bookkeeping), **O-2** (planning artefacts), **O-3** (delegate authorship of the CI skeleton), **O-4** (map completeness gate) added to §File Ownership Map by task t_9b247143.
- Empirical basis for O-1's evidence command (t_9b247143, `feat/mvp` at `32b8665`): the `pinset` diff returns **unchanged** at C0, `22735db` (C7), `f30a35b` (C4), `401b4b3` (C8) and the tip, and **flags** a version bump, an added direct require (block or single-line form), a dropped pin, a changed `go` directive and a changed module path; `go.sum` gained 41 lines with **0 deletions** across the whole branch.
- Post-MVP containerization/kustomize phase — board `autopen` card texts read 2026-12-11 (task **t_13738290**): the four `ready` cards `t_2b9c6d22` (Dockerfile + `.dockerignore` + build support), `t_70f9e104` (k8s manifests, kustomize base/overlays, `deploy/README.md`), `t_a506fae7` (manifest inventory + target layout note), `t_31a249e5` (validation spec, toolchain pins, parity fixtures), plus their `todo` successors `t_38eed5e3` (image publish pipeline), `t_b0bf6f35` (image/supply-chain hardening + review note), `t_e4c740aa` / `t_c95d53df` (verification + review, one PR each), `t_e821ff9e` (manifest conversion), `t_eb84c0e4` (CI validation job), and the owner's epics `t_f862a4d9` / `t_859ca62b` — the source of every path enumerated in the map's phase rows, of the **C14** id, of delegate rule **O-3b**, and of collision rules 8–10. Grounded against the shipped tree at `origin/main` `6a47aeb` (107 tracked files: seven `deploy/k8s/*.yaml`, one `Dockerfile`, `.forgejo/workflows/ci.yml`, no `scripts/`, no chart, no `.github/`), and against `t_946a297e`'s post-merge O-4 run (`paths=104 rows=78 unmapped=0`), which is the baseline this amendment must not regress.
