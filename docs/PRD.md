# PRD: autopen — Break-Glass GitHub Pull Request Approval Service

**Status:** Draft v2 · **Date:** 2026-12-10 · **Language:** Go (module `forgejo.tailf3731.ts.net/gigawhat/autopen`) · **License:** Apache-2.0 · **Deployment:** Kubernetes · **GitHub App:** new standalone App

---

## 1. Executive Summary

**Problem Statement.** When an emergency change is blocked by required code reviews ("break glass"), the on-call engineer must wait for a human reviewer — often hours — or manually bypass branch protection in an opaque, unaudited way.

**Proposed Solution.** `autopen` is a **stateless** Go service with a web UI, deployed as a single k8s Deployment. Engineers sign in via a **new standalone GitHub App (OAuth)** and submit a break-glass request: the PR URL and a reason. The service verifies the requester has **at least write access** to the repo through the GitHub App API, then **the App approves the PR** on GitHub. Every event is emitted as a **structured JSON log line to stdout**, collected by the cluster's log pipeline (which provides persistence and audit querying). No database, no alerting — by explicit decision.

**Success Criteria (measurable):**

| # | KPI | Target |
|---|-----|--------|
| 1 | Requests receiving a definitive outcome (approved or denied-with-reason) within 30 s of submission | 100 % |
| 2 | p95 latency form submit → GitHub approval recorded | < 10 s |
| 3 | Approvals granted to users without write access | 0 (policy tests + quarterly log-pipeline audit review) |
| 4 | Break-glass events emitted as complete structured JSON (requester, PR, reason, permission evidence, outcome, request ID); log pipeline delivery | 100 % / > 99.9 % |
| 5 | Median time "PR blocked on required reviews" → "PR approvable" for on-call engineer | < 5 min (vs. > 8 h waiting for a human) |
| 6 | Service availability (health-check based) | 99.9 % |

---

## 2. User Experience & Functionality

### User Personas

| Persona | Description | Core need |
|---|---|---|
| On-call engineer (primary) | Has write access; PR blocked by required reviews; incident in progress — may or may not be the PR author | Approve a stuck PR in < 5 min with a documented reason |
| Security / audit engineer | Reviews break-glass usage after the fact via the log pipeline | Complete, tamper-evident trail: who, what, why, when, outcome |
| Repo / App admin | Installs and configures the GitHub App | Low-ops deployment; unambiguous errors; configurable controls |

### User Stories & Acceptance Criteria

**S1 — Break the glass.** *As a user with write access to a repository, I want to submit a PR URL and a reason, so that the service approves the PR on my behalf and I can merge the hotfix.*

- **Any** user with at least write access may submit for a PR — including but not limited to the PR author (covers "author is unreachable" emergencies). Author-only mode remains available as a config toggle (`REQUIRE_AUTHOR`, default **false**).
- Form accepts a well-formed GitHub PR URL (`https://github.com/{owner}/{repo}/pull/{n}`) and a reason (10–5000 chars, required).
- On submit, the PR is approved via the GitHub App within 30 s; success screen shows a link to the resulting GitHub review.
- The GitHub review is attributed to the App and its body contains: requester handle, reason, request ID, and a clear "🚨 break-glass" marker.
- Requester identity is re-verified with their OAuth user token on every request (cookie is never trusted alone).
- The success screen carries a caveat: if the repo's branch protection requires **code owner** approval, the App's approval may not satisfy that requirement (the App is not a code owner) — merging can remain blocked. Also documented in the runbook.

**S2 — Clear denials.** *As a user, I want explicit, actionable denial reasons so I know what to do.*

- Every denial renders a machine-readable code + human message: `NOT_INSTALLED` (App not installed on repo), `NO_WRITE_ACCESS` (states that write access was **not found** for the requester — never enumerates other collaborators or their permission levels), `PR_NOT_OPEN`, `NOT_AUTHOR` (only when `REQUIRE_AUTHOR=true`), `ALREADY_APPROVED` (distinguishes current vs. stale), `COOLDOWN` (with retry-after), `RATE_LIMITED`, `ERROR` (GitHub API failure, with code).

**S3 — Audit trail.** *As a security engineer, I want a complete, tamper-evident record of every break-glass event so I can review and detect misuse.*

- Every request — approved, denied, or errored — emits one structured JSON event to stdout via `slog`: request ID, requester (login + user ID), repo, PR number/URL/head SHA, PR title, reason, permission evidence, outcome + code, timestamps (received, decision, GitHub completion).
- Permission evidence is limited to the requester's own account (write access found / not found); no other collaborators' identities or permissions appear in any log line.
- Events are append-only by construction (logs are never mutated); immutability and retention (≥ 13 months) are properties of the log pipeline, documented in the runbook.
- No update/delete path exists anywhere in the service; secrets never appear in any log line (CI-asserted).

**S4 — Scope = installed repos.** *As a repo admin, I want the service to act only on repos where the App is installed, so the blast radius is explicit.*

- All repos the App is installed on are in scope (no allowlist in MVP); requests against uninstalled repos are denied `NOT_INSTALLED`; scope resolution is logged per request.

### Non-Goals

- **No merging** — the service approves only; the author merges manually (explicitly chosen).
- No human-in-the-loop approval — fully automated by design.
- **No database** — the service is stateless; audit persistence is provided by the log pipeline (explicitly chosen: "just structured logs to stdout").
- **No alerting** (Slack/PagerDuty/etc.) — explicitly declined; the log pipeline is the notification/audit mechanism.
- No user-facing `/history` page (v1.1 candidate; would require a small store — see Roadmap).
- No branch-protection or repo-settings management.
- No non-GitHub hosts in v1 (GitHub.com + self-hosted GHES; no Forgejo/GitLab).
- No approval revocation or auto-expiry (v2.0 roadmap).
- No Slack/mobile UI.
- Org membership alone is never treated as repo access — access = collaborator permission on the repo.

---

## 3. AI System Requirements

Not applicable — this system contains no AI/LLM components.

---

## 4. Technical Specifications

### Architecture Overview

Single Go binary (Go 1.27+), **stateless**, stdlib `net/http` routing (Go 1.22+ method+path patterns), server-rendered `html/template` pages, no JS framework. All mutable state it needs (idempotency, staleness) is derived live from the GitHub API; the only in-memory state is rate limiting.

```
Browser ──(1) GET /──────────────► autopen (single Go binary, k8s)
        ◄──(2) 302 → github.com/login/oauth/app/authorize?app_id=..&scope=read:user&state=…
        ──(3) /login/callback?code=…──►
   exchange code (App JWT) → user access token → GET /user
        ◄──(4) encrypted session cookie (AES-256-GCM, HttpOnly, Secure, SameSite=Lax, 8 h)
        ──(5) POST /requests {pr_url, reason, csrf}──►
   Policy engine (pure function, table-tested) ──(6) GitHub API:
     • App JWT → GraphQL repository { installation { id } }
       null / repo not visible → NOT_INSTALLED   (correct for public AND private repos)
     • App installation token (from that id) →
       • fetch PR: must be OPEN, (draft allowed?)   (else PR_NOT_OPEN)
       • author check when REQUIRE_AUTHOR=true      (else NOT_AUTHOR)
       • GraphQL collaboratorRoles (paginated): WRITE/MAINTAIN? (else NO_WRITE_ACCESS)
       • list App-authored reviews: one-time per (PR, head SHA)
         + in-memory cooldowns                      (else ALREADY_APPROVED / COOLDOWN)
   Approver ──(7) POST /repos/{o}/{r}/pulls/{n}/reviews {event: APPROVE, body: reason…}
   Audit ──(8) one structured JSON event → stdout → k8s log pipeline
```

**Component layout**

| Path | Responsibility |
|---|---|
| `cmd/autopen` | Entrypoint, wiring, graceful shutdown |
| `internal/config` | Env-based config + validation at startup |
| `internal/session` | Token encryption (AES-256-GCM), cookie handling, CSRF |
| `internal/githubapp` | App JWT, user-token exchange, installation tokens (1 h, cached), REST (`google/go-github`) + GraphQL (`shurcooL/githubv4`) clients, configurable `GITHUB_API_BASE` |
| `internal/policy` | Pure decision function over inputs (user, PR, permission, prior reviews, window counts) → outcome + code; no I/O |
| `internal/audit` | `slog` JSON event emitter (single event shape, all fields) |
| `internal/ratelimit` | In-memory rolling windows (`golang.org/x/time/rate`) |
| `internal/web` | HTTP handlers + templates (`/` form, result, `/healthz`, `/readyz`) |

### Integration Points

| Integration | Detail |
|---|---|
| GitHub App OAuth (user-to-server) | New standalone App; `app_id` + callback URL; **minimal scope `read:user`** (identity only — all repo actions use the App's installation token, never the user's write credentials); exchange via `POST /app/user-access-tokens` with App JWT; `state` param for CSRF |
| GitHub App installation token | `POST /app/installations/{id}/access_tokens` (App JWT) → short-lived token for all repo reads/writes |
| App repository permissions | Minimum: **Pull requests: Read & Write**, **Contents: Read** (exact permission matrix validated in an implementation spike) |
| Installation detection | GraphQL `repository { installation { id } }` via **App JWT** (not a 404 status check — a JWT can read public repos that the App is *not* installed on, where `installation` is null); `null` or repo not visible ⇒ `NOT_INSTALLED`; also yields the installation ID for the token call. Exact shape verified in an implementation spike |
| Permission verification | GraphQL `repository { collaboratorRoles(affiliation: <cfg>, permissions: [WRITE, MAINTAIN]) }`; requester must be present. **Paginated** — loop while `pageInfo.hasNextPage` (100/page cap), bounded at a sane max. `affiliation` configurable: default `DIRECT`; `ALL` additionally covers org/team grants (see Risk R1) |
| Idempotency / staleness | `GET /repos/{o}/{r}/pulls/{n}/reviews` → filter to reviews authored by the App (author-identity match — `slug` vs `slug[bot]` vs Bot-typed actor — pinned down in the spike), compare `commit_id` to PR `head.sha` (state lives in GitHub, not in the service) |
| Approval | `POST /repos/{o}/{r}/pulls/{n}/reviews` with `event: APPROVE`; body = break-glass marker + requester + reason + request ID |
| Structured logging | `log/slog` JSON handler → stdout; every line carries `request_id`; consumed by the cluster log pipeline (the audit system of record) |
| Kubernetes | Single-replica Deployment (see Deployment), k8s Secret for keys, Ingress + TLS, liveness/readiness probes |

### Request Lifecycle (exact order of checks)

1. **Authn:** decrypt session → `GET /user` (60 s TTL cache) to confirm the token is live.
2. **Parse** PR URL: must be a well-formed PR URL on an allowed GitHub domain (default `github.com`).
3. **Installation:** GraphQL (App JWT) `repository { installation { id } }` → `null` or repo not visible ⇒ deny `NOT_INSTALLED`. Deliberately not a 404 status check: an App JWT can read *public* repos that the App is not installed on, in which case `installation` is `null`. The same message is used for private-not-installed and public-not-installed (no repo-existence leakage).
4. **PR state:** must be `OPEN` (drafts allowed, `ALLOW_DRAFTS`, default true).
5. **Author check** (only when `REQUIRE_AUTHOR=true`, default **false**): PR author == requester, else deny `NOT_AUTHOR`.
6. **Permission:** GraphQL collaborator check; absent ⇒ deny `NO_WRITE_ACCESS` (log the permission actually found as evidence).
7. **Idempotency:** prior App review on the **current** `head.sha` ⇒ `ALREADY_APPROVED` (friendly, not an error); a prior review on an **older** head SHA (stale after new commits) ⇒ re-approval allowed.
8. **Cooldowns:** in-memory per-user (default 5/h) and per-repo (default 20/h) rolling windows; exceeded ⇒ `COOLDOWN` with `retry-after`.
9. **Approve** via installation token.
10. **Audit:** one structured JSON event on every path — outcome `APPROVED` | `DENIED` | `ERROR` + code — so nothing is silent.

### Test Strategy

- **Unit:** policy engine is a pure function → exhaustive table tests (permission matrix × PR state × author-mode × staleness × cooldowns); PR-URL parser; config validation.
- **Integration:** `httptest` fakes of the GitHub REST + GraphQL APIs; full flow: login → submit → assert exact approval call + exact JSON log event for every outcome code; assert no secret material in any emitted line.
- **E2E (gated by CI secrets):** disposable GitHub org with the App installed; real login with a throwaway account; assert the review appears and a non-writer is denied.
- **Security regression:** CSRF token, cookie flags, OAuth `state`, "no secrets in logs" assertions run in CI.

### Security & Privacy

- **Least privilege:** App holds only PR + Contents read permissions; user OAuth scope is `read:user` only.
- **Secrets:** App private key + `SESSION_KEY` in a k8s Secret (env injection); never logged, never in URLs; CI assertion that no log line contains key material.
- **CSRF:** per-session token bound to forms; OAuth `state` parameter (validated on callback).
- **OAuth edge cases:** user cancels consent (`?error=access_denied`) → friendly "sign-in cancelled" page, no session created; a token later revoked/invalid (401 on `GET /user`) → session cookie cleared, redirect to login with a notice.
- **Cookie:** AES-256-GCM-encrypted, HttpOnly, Secure, SameSite=Lax, 8 h TTL.
- **Rate limiting:** in-memory per-user/per-repo windows (above) + HTTP-level limit on `POST /requests`.
- **Privacy:** log output contains GitHub login, user ID, repo/PR metadata, and the user's own reason text — and nothing else. Source code is never fetched. Reason text is template-escaped on render; stored verbatim in the log.
- **Abuse (accepted risk, R3):** any write-access user can self-approve a risky PR (per decision #1). Mitigations: review body is public on the PR, complete audit via the log pipeline.

### Deployment (Kubernetes)

- **One Deployment, `replicas: 1`** — the rate limiter is in-memory; a single replica keeps cooldown guarantees exact. (Multi-replica dilutes in-memory windows ~N×; acceptable only with the v1.1 shared-store limiter.)
- k8s **Secret** → `GITHUB_APP_PRIVATE_KEY`, `SESSION_KEY`; the rest of config via ConfigMap/env.
- **Probes:** `/healthz` (liveness), `/readyz` (readiness).
- **Ingress + TLS** (Secure cookies require HTTPS end-to-end).
- **Self-monitoring:** `/metrics` (Prometheus) on the same listener — request rate, outcome-code counters, latency histogram; standard infra observability, not break-glass alerting.
- **Hygiene:** HTTP security headers (CSP, `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`); `/logout` clears the session cookie.
- Logs: stdout → node log agent → pipeline; retention ≥ 13 months configured **on the pipeline**, documented in the runbook.

### Configuration (env vars)

| Var | Default | Purpose |
|---|---|---|
| `GITHUB_APP_ID` | — | App ID (required) |
| `GITHUB_APP_PRIVATE_KEY` | — | PEM private key (required) |
| `GITHUB_API_BASE` | `https://api.github.com` | GHES support |
| `SESSION_KEY` | — | 32-byte base64 (required) |
| `REQUIRE_AUTHOR` | `false` | Restrict break-glass to the PR author |
| `PERMISSION_AFFILIATION` | `direct` | `direct` \| `all` (include org/team grants) |
| `ALLOW_DRAFTS` | `true` | Allow break-glass on draft PRs |
| `RATE_USER_PER_HOUR` | `5` | Per-user rolling window |
| `RATE_REPO_PER_HOUR` | `20` | Per-repo rolling window (incident-storm cap) |
| `ADDR` | `:8080` | Listen address |
| `LOG_LEVEL` | `info` | `debug` adds request traces |

---

## 5. Risks & Roadmap

### Phased Rollout

- **MVP (v0.1):** the complete loop above — OAuth login (incl. cancel/revoked edge cases), form, policy engine, approval, structured JSON logging, health/ready checks, `/metrics` (Prometheus: request rate, outcome-code counters, latency histogram — infra self-monitoring, not break-glass alerting), HTTP security headers (CSP, `X-Content-Type-Options`, `Referrer-Policy`) + `/logout`, a real README (replaces the stub), Dockerfile + k8s manifests (Deployment, Service, Ingress, Secret/ConfigMap, PDB, resource limits), GitHub App creation + installation runbook, CI (unit + httptest integration + gated E2E), and an implementation spike pinning the GraphQL `installation` field shape and App review author identity.
- **v1.1:** lifecycle tracking via `pull_request` webhooks (logged to stdout, so it stays log-pipeline-only); `PERMISSION_AFFILIATION=all` for team-granted access; GHES hardening; **optional** shared-store rate limiter + user `/history` page if multi-replica scale or per-user history is ever wanted.
- **v2.0:** security dashboard — only if a queryable audit store (e.g., Postgres) is adopted later; approval auto-expiry/revocation; enterprise Sign-in-with-GitHub federation; multi-App tenancy.

### Technical Risks

| # | Risk | Mitigation |
|---|---|---|
| R1 | `collaboratorRoles(affiliation: DIRECT)` misses users whose write access comes via org teams → false denials during a real emergency | Config switch to `all` (v1.1); denial message states the effective permission found; validate exact GraphQL shape in an implementation spike |
| R2 | New commit after approval makes it stale → merge still blocked → user frustrated | One-time rule keyed on (PR, **head SHA**) via GitHub's reviews API; detect staleness via `review.commit_id` vs `head.sha`; allow re-approval with a UI hint |
| R3 | Rubber-stamping: any write-access user self-approves a risky PR | **Accepted risk** (break-glass *is* emergency; any-writer access per decision #1); public review body on the PR; complete audit via log pipeline |
| R4 | GitHub secondary rate limits during an incident storm | Per-repo 20/h cap; honor `Retry-After` on 403/429; audit as `ERROR`; clean user message |
| R5 | In-memory rate limiter resets on restart / pod reschedule; dilutes ~N× across replicas | `replicas: 1` in MVP keeps guarantees exact; worst case after restart is a brief window with no cooldown — bounded by GitHub-side staleness check (R2) which is the primary idempotency control |
| R6 | App JWT / user-token mishandling | 1 h tokens with caching; secrets in k8s Secret; "no secrets in logs" CI assertion |
| R7 | Audit durability = log-pipeline durability: if the pipeline drops logs, the audit trail has gaps | Single event per request, logged synchronously; pipeline delivery > 99.9 % is a tracked KPI; document pipeline HA in the runbook |
| R8 | Installation detection via 404 is unreliable: an App JWT can read **public** repos that the App is not installed on → false `NOT_INSTALLED` misses, then opaque failure at approval | GraphQL `repository { installation { id } }` (null ⇒ not installed, works for public + private); shape verified in the implementation spike before MVP code lands |
| R9 | App review author identity (`slug` vs `slug[bot]` vs Bot-typed actor) varies across REST/GraphQL → idempotency filter misfires (duplicate approvals or missed staleness) | Spike pins the exact author representation; filter matches defensively (app identity where exposed, plus body-marker fallback) |
| R10 | Concurrent submissions for the same PR (two users racing) → both pass the "no existing review" check | Worst case is a duplicate App approval on the same commit (harmless — still just an approval) or the second request returning `ALREADY_APPROVED`; no locking required for MVP |

### Decisions (resolved 2026-12-10)

1. **`REQUIRE_AUTHOR=false`** — any user with write access can break glass for a PR (author-only remains a config toggle).
2. **No alerting channel** — audit is structured JSON to stdout via the log pipeline only.
3. **Deployment: Kubernetes** — single-replica stateless Deployment.
4. **New standalone GitHub App** — minimal permissions, isolated from existing org Apps.
