# GitHub API spike — real-GitHub verification results (C1, REQ-55)

- **Date / host:** 2026-12-11, github.com (live API; not simulated — every result below was captured from a real response; raw captures in the spike workspace, fixtures in `test/fixtures/`).
- **Spike credentials:** GitHub App `autopen-new` (id `6169938`, OAuth client id `Iv23liDEbMEM1HXv18gi`), registered by the spike owner and installed on the `gigawhat` account (installation `191724994`) over 3 public repos. Registered permissions at start: `contents: read`, `metadata: read`, `pull_requests: write`. No secrets are recorded in this file or in any fixture.
- **Targets:** `gigawhat/zz-autopen-spike-20261211-0637` (classic branch protection: 1 required approval) and `gigawhat/zz-autopen-spike2-20261211-0643` (rulesets arm). Both disposable; staged for the positive re-test, to be deleted at the end of the board (the live App is also needed by the Phase 7 gated E2E, gate A6).
- **Scope guard (A-50):** spike code lives in a throwaway scratch dir outside the repo; only this note + `test/fixtures/*.json` land in `feat/mvp`.

## Verdict summary

| ID | Question | Verdict | One line |
|---|---|---|---|
| A-1 | OAuth web-flow endpoints | **PASS** | PRD's `/app/user-access-tokens` is gone (POST 404 / GET 401); the documented web flow is real and validates the registered client. |
| A-2 | App `APPROVE` satisfies required reviews | **FAIL as registered — premise conditional** | Approval is *created* but *not counted* under a `contents: read` registration (classic **and** rulesets). Documented rule: approvals count only if the App has `contents: write`. **Escalated to PRD owner** — one registration flip + staged canary re-test closes it. |
| A-3 | GraphQL `installation` field | **PASS (REST fallback)** | No `installation` field on `Repository`; App JWTs cannot use the GraphQL API at all (401 on any query). C4 must use REST `GET /repos/{o}/{r}/installation` with the **App JWT** (200 found / 404 not-found captured). |
| A-4 | Collaborator-role query shape | **PASS** | `collaboratorRoles` does not exist; real shape is `collaborators(affiliation:, login:, first:) { edges { node { login databaseId } permission } }` — `login:` filter confirmed, A-12 paging cap moot. Works with the installation token. |
| A-5 | App review author identity | **PASS** | REST: `user.login = <slug>[bot]`, `user.type = Bot`. GraphQL: `author.login = <slug>` (no suffix), `__typename = Bot`. Same token's `viewer` is `<slug>[bot]`/`User` — C4 must handle all three surfaces. |
| A-6 | Exact App permission matrix | **PASS (with a correction)** | Matrix captured empirically. **Correction for the runbook (C11): the App must be registered with `Contents: Read & Write`** — `Contents: read` silently voids the core approval feature (A-2 root cause). |

## A-1 — OAuth user-token flow

**Question (PLAN verbatim):** Which OAuth endpoints and credentials does login use? The PRD shows `github.com/login/oauth/app/authorize?app_id=…` + `POST /app/user-access-tokens` + App JWT.

**Evidence (real client `Iv23liDEbMEM1HXv18gi`):**
- `POST /app/user-access-tokens` (App JWT) → **404 Not Found**; `GET` variant → 401. The PRD endpoint does not exist in the current API (also absent from the current OpenAPI spec, per the pre-App spec check). *(fixtures: `a1-user-access-tokens-404`)*
- `GET https://github.com/login/oauth/authorize?client_id=…&state=…&scope=read+user+user:email` → **302** to `https://github.com/login?client_id=…&return_to=…` with `client_id`, `state` and `scope` preserved. A registered client is accepted; the flow is the documented GitHub App web flow. *(fixture: `oauth-authorize-redirect`)*
- `POST https://github.com/login/oauth/access_token` with real client + garbage `code` (no `redirect_uri`) → 200 with `error=redirect_uri_mismatch` — i.e. the endpoint validates the client pair and **requires `redirect_uri` to equal the callback URL registered on the App**. *(fixture: `oauth-token-error`)*

**Design implication:** the C2/C4 contract stands as pinned (documented web flow, `GITHUB_CLIENT_ID` + `GITHUB_CLIENT_SECRET`). Two additions for C4/C10:
1. `ExchangeCode` **must send `redirect_uri`** matching the callback URL registered on the App (the token endpoint enforces it).
2. A full interactive E2E (user clicks authorize → code → token) needs a live consent session; the endpoint facts above are what the PRD's A-1 asked the spike to confirm. The PRD-owner ack on the two new env vars is collected in parallel per PLAN and unaffected.

## A-2 — Premise: does an App `APPROVE` satisfy required-review protection? **ESCALATED**

**Question (PLAN verbatim):** Does an App approval make the PR mergeable under (a) classic protection with 1 required approval and (b) a ruleset with 1 required approval?

### Experiment log (all live, `gigawhat` account)

1. **Baseline (classic arm).** `main` protected by classic protection: `required_approving_review_count: 1`, `dismiss_stale_reviews: false`, `require_code_owner_reviews: false`, `require_last_push_approval: false`, everything else disabled. *(fixture: `branch-protection`)* Clean PR `#5` → `mergeable: true, mergeable_state: blocked`. *(fixture: `pull-pr5-before-approve`)*
2. **App approval (classic arm).** `POST /pulls/5/reviews {event: APPROVE}` with the installation token → **200** (review `6302140980`, author `autopen-new[bot]`). Then `mergeable_state` stays **`blocked`** through 120 s of polling and re-checks at +10 min. The approval exists on the PR but is **excluded from the merge decision**. *(fixtures: `review-approve-app`, `pull-pr5-after-approve`, `reviews-list-rest`, `reviews-list-graphql`)*
3. **Control.** PR-author self-approval via the owner's user token → **422 "Can not approve your own pull request"**. This proves the required-review machinery is alive and that GitHub treats the App bot as a *distinct* reviewer (not as the author) — the exclusion is the permission rule below, not an author-confound. *(fixture: `self-approval-rejected-422`)*
4. **Rulesets arm.** Created on the second spike repo: `pull_request` ruleset, enforcement `active`, 1 required approval, nothing else. *(fixture: `ruleset-created`)* Canary PR `#1` → `mergeable: true, mergeable_state: blocked`; App approval → **200** but still **`blocked`** after 90 s. **Classic and rulesets behave identically** — this answers the open parity question in the community research doc below. *(fixture: `pull-ruleset-canary-after-approve`)*

### Root cause (documented rule)

GitHub's docs say required approvals must come from people with **write permissions in the repository** (Apps are never mentioned). Multiple independent 2026 controlled experiments (nateinaction/factory issue #18 + its research doc, giantswarm/roadmap #4349, mergewatch #706, a dev.to canary) all converge on:

> **An App's approval counts toward required approvals only if the App is registered with `contents: write`. With `pull_requests: write` only, the review is created (200) but silently ignored.**

That is exactly the state observed in steps 1–4 (registration: `contents: read`). Related documented facts: an App cannot approve a PR *it authored* (422); an App cannot be a CODEOWNER (staff answer — the PRD's code-owner caveat stays a real limitation); "most recent reviewable push" is satisfied by any approver other than the last pusher (an App approval counts there).

### Disposition

- **Recorded result:** as registered, App approval does **not** satisfy required reviews (both arms) → per PLAN §Planner dispositions this **escalates to the PRD owner** (the pending A-2 ack).
- **Not a product-death finding:** the premise is expected to hold once the App is registered with `Contents: Read & Write` — but that changes the A-6 registration matrix the runbook (C11) must publish (PRD §4/Sec says "Contents read"; the spike shows that voids the core feature). `Contents: write` is **functionally unused** by the service (source is never fetched, REQ-20) — it exists solely to make GitHub count the approval.
- **C4 impact (binding until the owner acks):** the *approval half* of C4 (`Approve`, `ListAppReviews`) stops; installation/permission/review-list work proceeds per PLAN.
- **Positive re-test is staged, one human step away** (exact procedure at the end of this section).

### Positive re-test procedure (for the follow-up run after the owner flips the permission)

1. Owner (web UI): App settings → `autopen-new` → Permissions → **Contents: "Read and write"** → Save. *(No API path exists from this machine: `PATCH /user/apps/{slug}` and `PATCH /apps/{slug}` both 404 — the app-update endpoints are gone/unreachable; no browser login session exists here.)*
2. Re-issue the installation token (`POST /app/installations/191724994/access_tokens` with a fresh App JWT) — the issued `permissions` must show `contents: write`.
3. Free check first: `GET /repos/gigawhat/zz-autopen-spike-20261211-0637/pulls/5` — if the *existing* approval now counts, `mergeable_state` flips `blocked → clean` on its own (record that too).
4. If still blocked: App (new token) approves canary **PR 7** on the classic-protection repo → expect `clean` within ~60 s. *(fixture staged: `pull-canary-before-reregistration`)*
5. Rulesets arm: App approves canary **PR 1** on the rulesets repo (dismiss its old review first if GitHub refuses re-approval, or open a fresh PR) → expect `clean`.
6. Flip the A-2 verdict in this note to PASS and re-capture the two PR fixtures; the board comment + completion metadata below carry the same steps.

## A-3 — Installation lookup

**Question (PLAN verbatim):** What returns the installation ID for a repo under the App JWT; how do null / not-visible look?

**Evidence:**
- GraphQL: `repository { installation }` → schema error `Field 'installation' doesn't exist on type 'Repository'` (undefinedField) with a user token — the field is gone from the schema, token-independent. *(fixture: `graphql-installation-field-error`)*
- **App JWT cannot use the GraphQL API at all**: even `{ viewer { login } }` with a valid App JWT → **401 Bad credentials**. So "is the field available to an App JWT" resolves as *JWTs have no GraphQL access* — the REST fallback is not just an alternative, it is the only option for a JWT.
- REST fallback (A-3's pinned default): `GET /repos/{owner}/{repo}/installation` **with the App JWT** → **200** `{id, client_id, account{…}, repositories…}` on an installed repo; **404** `{"message":"Not Found"}` on a repo the App is not installed on. *(fixtures: `installation-found`, `installation-not-found`)*
- Auth semantics (measured, all three token types):

| Endpoint | App JWT | User token | Installation token |
|---|---|---|---|
| `GET /repos/{o}/{r}/installation` | **200** | 401 | 401 ("JWT could not be decoded") |
| `GET /installation/repositories` | 401 | 403 | **200** |
| `GET /user` | 401 | **200** | 403 |

**Design implication for C4:** `InstallationID(ctx, owner, repo)` must call the REST endpoint **with the App JWT** (never the installation token). Not-found is a bare 404 indistinguishable from a missing repo — C4 maps it to `NOT_INSTALLED` as designed (no repo-existence leakage).

## A-4 — Collaborator-permission lookup

**Evidence (installation token unless noted):**
- PRD's `collaboratorRoles` field: **does not exist** in the schema (verified in the 2026 schema; also pre-App).
- Real shape, confirmed live on both spike repos: `repository { collaborators(affiliation: DIRECT|ALL, login: <String!>, first: n) { totalCount edges { node { login databaseId } permission } } }`. **The `login:` argument exists** → login-filtered query pinned, A-12's 10-page cap is moot. *(fixture: `collaborator-graphql`)*
- `affiliation: ALL` accepted (enum verified live); `DIRECT`/`ALL` return identical results for a solo-owner repo — pass the config value through as-is (A-8).
- REST twin: `GET /repos/{o}/{r}/collaborators/{login}/permission` with the installation token → **200 `{"permission": "admin"}`**; list endpoint 200. *(fixture: `collaborator-rest`)*
- **Permission value casing differs by surface:** GraphQL `permission` = `ADMIN|MAINTAIN|WRITE|TRIAGE|READ|NONE` (uppercase enum); REST = lowercase strings. C5's `ParsePermission` must normalize both.

## A-5 — App review author identity (R9)

**Evidence (App `autopen-new`, slug from `GET /app`; fixture: `app-object`):**
- REST review list (installation token): `user.login = "autopen-new[bot]"`, `user.type = "Bot"`, `user.node_id = "BOT_…"`, `user.html_url = https://github.com/apps/autopen-new`. *(fixture: `reviews-list-rest`)*
- GraphQL review list (installation token): `author.login = "autopen-new"` (**bare slug, no `[bot]`**), `author.__typename = "Bot"`. *(fixture: `reviews-list-graphql`)*
- Same token's `viewer` (GraphQL): `login = "autopen-new[bot]"`, `__typename = "User"` — a third surface with yet another login/typename pair.

**Answer to the PRD's `slug` vs `slug[bot]` vs Bot-type question:** all three, depending on surface. **C4 `ClassifyPrior` must match:** REST `user.type == "Bot" && user.login == slug + "[bot]"`; GraphQL `__typename == "Bot" && author.login == slug` (slug fetched once via `GET /app` with the App JWT, per A-44). Keep the A-14 marker-line fallback as the secondary identity check.

## A-6 — App permission matrix (registered + empirical)

**Registered at spike start:** `contents: read`, `metadata: read`, `pull_requests: write` (exactly the A-6 "recommended default" — which A-2 shows is *insufficient*). **Corrected registration (runbook/C11 must publish): `pull_requests: Read & Write`, `metadata: Read` (implicit), `contents: Read & Write`.** No webhook events needed.

**Empirical matrix with the installation token** *(fixture: `app-permission-probes`; auth-semantic rows in the A-3 table)*:

| Call | Result |
|---|---|
| `GET /repos/{o}/{r}` (metadata) | 200 |
| `GET /repos/{o}/{r}/contents/` and `/git/trees/main` (contents read) | 200 |
| `GET /repos/{o}/{r}/pulls` | 200 |
| `GET/POST …/pulls/{n}/reviews` | 200 (create) — but see A-2: the approval is not *counted* without `contents: write` |
| `GET /repos/{o}/{r}/collaborators[/{login}/permission]` | 200 (works on the read-only registration — C4 permission lookup needs no extra grant) |
| `GET /repos/{o}/{r}/branches/{b}/protection` | **403** "Resource not accessible by integration" (no Administration grant — fine, C4 never reads protection) |
| `GET /user` | **403** (installation tokens cannot call `/user` — C4 must never derive identity from it) |
| `GET /installation/repositories` | 200 (returns the 3 installed repos) |
| Contents file write probe | bare 404 anomaly — see "Platform findings" |

**Token format finding (for C4/A-25):** the issued installation token is `ghs_6169938_…`, **383 chars** — the post-2026 stateless format embedding app id + permissions (not the legacy 40-char `ghs_…`). C4 must not validate on token length/prefix shape beyond `ghs_`; the 1 h cache (A-25) is unaffected.

## Platform findings (recorded for C4/C11/C13 — none block MVP)

1. **Rulesets API restructured (2026):** `required_reviews` is no longer a rule type — review requirements now live in the `pull_request` rule (`required_approving_review_count`, `dismiss_stale_reviews_on_push`, `require_code_owner_review`, `require_last_push_approval`, `required_review_thread_resolution`, …), and `force_push` is gone (replaced by `update`/`deletion`/`non_fast_forward`). Ref patterns need the `refs/heads/` prefix; `exclude` is required; `enforcement: "evaluate"` is Enterprise-only (use `active`). Legacy-type payloads 422 with "data matches no possible input" (attempt 1 saw HTTP 500 for a different legacy payload). **Runbook must use the current shape** — and note ruleset *creation* works on a personal free public repo, so no org is needed for the spike's ruleset arm. *(fixtures: `ruleset-created`, `ruleset-legacy-rule-type-422`)*
2. **Contents-write anomaly:** `POST /repos/{o}/{r}/contents/{path}` returns a bare 404 for the repo owner's own full-`repo`-scope token on a healthy, non-archived repo (reproduced via the `gh` CLI too), while the git-data API (blobs/trees/commits/refs) and PR creation work normally. Platform/account-level quirk; informational — C13's fake GitHub never implements the contents-write path (REQ-20 never fetches source). *(fixture: `contents-write-404-quirk`)*
3. **App-management endpoints removed:** `GET /user/apps` and `PATCH /user/apps/{slug}` / `PATCH /apps/{slug}` all 404 — App registration/permission changes are web-UI-only from this account. *(basis of the A-2 human step)*
4. **Self-approval is API-rejected** (422) — relevant to C4: the requester can never be the reviewer; the NOT_AUTHOR path is a hard GitHub guarantee, not just policy. *(fixture: `self-approval-rejected-422`)*
5. **`repository.pullRequest(number:)` is the current GraphQL field** (bare `pull` no longer exists on `Repository`); `Actor` exposes no `databaseId` at interface level. C4's GraphQL queries should use `pullRequest` and avoid interface-level `databaseId`.

## Fixture manifest (`test/fixtures/`)

Envelope contract for C13 (consumed read-only by `internal/web/fakes_test.go`): `{fixture, captured_at, captured_by, auth, request{method, url, body?}, status, body, note?}` — `body` is the **verbatim real GitHub response** (raw JSON; `null` for HTML); `auth` names the token class the route expects (`app-jwt` | `installation-token` | `user-token` | `oauth-client` | `mixed`). The fake GitHub serves `status` + `body` per route; no fixture contains a secret.

| Fixture | Route | Auth | Status | Covers |
|---|---|---|---|---|
| `app-object` | `GET /app` | app-jwt | 200 | slug (A-44), registered permissions (A-6) |
| `app-installations` | `GET /app/installations` | app-jwt | 200 | installation resolution (A-3) |
| `installation-found` | `GET /repos/{o}/{r}/installation` | app-jwt | 200 | A-3 found |
| `installation-not-found` | same | app-jwt | 404 | A-3 not-found → NOT_INSTALLED |
| `graphql-installation-field-error` | `POST /graphql` | user-token | 200 (schema error) | A-3 field absent + JWT 401 note |
| `collaborator-graphql` | `POST /graphql` | installation-token | 200 | A-4 pinned query shape |
| `collaborator-rest` | `GET …/collaborators/{login}/permission` | installation-token | 200 | A-4 REST twin |
| `branch-protection` | `GET …/branches/main/protection` | user-token | 200 | A-2 classic config |
| `pull-pr5-before-approve` | `GET …/pulls/5` | installation-token | 200 | A-2 baseline (blocked) |
| `review-approve-app` | `POST …/pulls/5/reviews` | installation-token | 200 | A-2 approval + A-5 identity |
| `pull-pr5-after-approve` | `GET …/pulls/5` | installation-token | 200 | A-2 negative result (still blocked) |
| `self-approval-rejected-422` | `POST …/pulls/5/reviews` | user-token | 422 | control + platform finding 4 |
| `pull-canary-before-reregistration` | `GET …/pulls/7` | user-token | 200 | staged classic-arm canary |
| `pull-ruleset-canary-after-approve` | `GET …/pulls/1` (repo2) | user-token | 200 | A-2 rulesets arm (still blocked) |
| `ruleset-created` | `POST …/rulesets` | user-token | 201 | current-schema review ruleset |
| `ruleset-legacy-rule-type-422` | `POST …/rulesets` | user-token | 422 | platform finding 1 |
| `reviews-list-rest` | `GET …/pulls/5/reviews` | installation-token | 200 | A-5 REST identity |
| `reviews-list-rest-user` | same | user-token | 200 | A-5 cross-check |
| `reviews-list-graphql` | `POST /graphql` | installation-token | 200 | A-5 GraphQL identity |
| `app-permission-probes` | 9 probe routes | mixed | 200/403/404 | A-6 matrix |
| `contents-write-404-quirk` | `POST …/contents/…` | user-token | 404 | platform finding 2 |
| `oauth-authorize-redirect` | `GET /login/oauth/authorize` | oauth-client | 302 | A-1 web flow |
| `oauth-token-error` | `POST /login/oauth/access_token` | oauth-client | 200 (error) | A-1 client validation |
| `a1-user-access-tokens-404` | `POST /app/user-access-tokens` | app-jwt | 404 | A-1 PRD endpoint gone |

## Escalation (binding)

Per PLAN §Planner dispositions — *A-2 failure escalates to the PRD owner and blocks only the approval half of C4; installation/permission/review-list work proceeds; the pending A-2 owner ack is collected in parallel.*

- **Owner action requested:** flip `autopen-new` → Permissions → **Contents: Read & Write** (one web-UI click; no API path exists). Optionally a throwaway free org is no longer needed for the ruleset arm (current API works on personal free public repos) — but an org remains useful for the Phase 7 gated E2E.
- **C4 card:** approval half (`Approve`/`ListAppReviews` finalization) is **on hold** until the owner acks the corrected registration + the staged canary re-test passes; everything else in C4 proceeds.
- **If the owner declines the registration change:** the MVP cannot meet KPI 5/S1 (approvals would be silently ignored) — product-level decision needed (a different approval mechanism or a PRD change); the spike's negative fixtures are the evidence.

## Cleanup status

Staged for the positive re-test (kept, not deleted): both spike repos, classic protection on repo 1's `main`, the active ruleset on repo 2, canary PRs 7 (repo 1) and 1 (repo 2), the App + installation. Deletion of all of the above happens **at the end of the board** (after the Phase 7 gated E2E, gate A6, which also consumes the live App) — see the board comment on this card.
