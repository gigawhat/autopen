# autopen — Operations Runbook

**Audience:** the operator who creates the GitHub App, deploys the service, and runs the
log pipeline. **Content source:** the pinned contracts in [docs/PLAN.md](docs/PLAN.md)
(assumptions A-6, A-8, A-16, A-22, A-27, A-28, A-47) and [docs/PRD.md](docs/PRD.md) —
this runbook states what those contracts require operationally; where it and the code
disagree, the plan is the contract of record and the discrepancy is a defect to report.

Covered: GitHub App creation (§1) → installation (§2) → Kubernetes deployment (§3) →
code-owner caveat (§4) → log pipeline: retention, immutability, HA (§5) → GHES (§6) →
drain and PDB (§7) → accepted risks and limits (§8).

---

## 1. Create the GitHub App

autopen is a **new standalone GitHub App** (PRD decision D4) — one App per environment.

1. On GitHub: **Settings → Developer settings → GitHub Apps → New GitHub App**.
2. Fill in:
   - **GitHub App name:** `autopen`. The slug fixes the review author identity: the service
     matches the App's prior reviews by `<slug>[bot]` (A-5/A-44), so pick the slug
     deliberately — it appears as the reviewer on every approved PR.
   - **Callback URL:** `https://__HOSTNAME__/login/callback` — the deployed Ingress hostname
     (§3) plus the `/login/callback` route. GitHub uses this registered URL for the
     browser redirect. The service sends `PUBLIC_BASE_URL` plus `/login/callback` in the
     token exchange, so it must match the registered URL. The Ingress must serve
     this path with TLS (§3.3).
   - **Webhook:** none. The MVP has no webhook endpoint (OOS-12) — leave both fields empty.
3. **Repository permissions — least privilege (REQ-40, matrix A-6):**

   | Permission | Set to | Why |
   |---|---|---|
   | Pull requests | **Read & Write** | the only write action the App performs: `POST /repos/{o}/{r}/pulls/{n}/reviews` with `event: APPROVE` |
   | Metadata | **Read** | granted by GitHub to every App; covers the collaborator-role query |
   | Contents | **Read — only if the spike requires it** | source code is never fetched (REQ-20); the spike (`docs/notes/spike-github-api.md`, A-6) records whether the GraphQL shape needs it. Do not grant by default. |

   Request **no** other repository permission.
4. **User token permissions:** **Read user data** (`read:user`) only. The user OAuth token is
   used for `GET /user` (identity re-verification) only; every repository action uses the
   App's installation token (REQ-2).
5. **Generate the private key** and note the **App ID**. Both go into the k8s Secret (§3.4):
   the key is never stored in this repo and never appears in any log line (REQ-41).
6. On the created App's settings page, copy the **Client ID** (→ ConfigMap) and generate the
   **Client Secret** (→ k8s Secret). Login uses the standard GitHub App user-authorization
   web flow: the browser is sent to `/login/oauth/authorize?client_id=…&scope=read:user&state=…`,
   and the callback exchanges the code at `/login/oauth/access_token` with `client_id` +
   `client_secret` (A-1; the two vars are the audit's accepted addition, owner ack pending).
   **Client-secret handling:** it lives only in the k8s Secret `GITHUB_CLIENT_SECRET`; it is
   never logged (REQ-41) and never placed in any URL, `Location` header, or redirect.

## 2. Install the App

1. **Settings → Install App**: choose the account (organization or user) and the repositories.
2. **Scope is exactly the install footprint** (REQ-12): every repo the App is installed on is
   in scope, and there is **no allowlist** (OOS-10). For an org installation, select the
   repositories explicitly — or "All repositories" as your own scope decision.
3. Grant exactly the permission matrix from §1 when prompted.
4. A repo where the App is **not** installed yields `NOT_INSTALLED` for every request — the
   same message for public-not-installed and private-not-installed (no repo-existence
   leakage, REQ-26). Install the App on a repository before expecting break-glass to work
   there.

## 3. Kubernetes deployment

The deployment artifacts are a **Kustomize tree** in `deploy/k8s/` — the MVP's 7
manifests as the token-faithful base (`deploy/k8s/base/`) plus the environment overlay
(`deploy/k8s/overlays/prod/`) — and a multi-stage `Dockerfile`
(`golang:1.27` → `gcr.io/distroless/static-debian12:nonroot`, `CGO_ENABLED=0`, port 8080;
A-29). The manifests carry `__UPPER_SNAKE_PLACEHOLDER__` tokens for every
cluster-specific value; the render is valid YAML only after substitution.

The flat top-level copies of the 7 manifests are removed with the migration:
`deploy/k8s/` contains exactly `base/` and `overlays/`. The rendering entrypoint is the
**overlay** — `deploy/README.md` is the how-to of record, and the single documented
deploy flow is render → substitute → apply (§3.1–§3.3).

### 3.1 Placeholder table (canonical)

Every cluster-specific value in `deploy/k8s/` is a `__UPPER_SNAKE_PLACEHOLDER__` token
(A-47). **This table is the single canonical documentation of the tokens** (the C10
contract: "each documented once in `docs/runbook.md`"):

| Value | Token(s) in manifests | Appears in | Example |
|---|---|---|---|
| k8s namespace | `__NAMESPACE__` | all 7 manifests | `autopen` |
| Container image | `__IMAGETAG__` | the prod render's `deployment.yaml` `image:` line — the base's `__REGISTRY__/__IMAGE__` resolves to `ghcr.io/gigawhat/autopen` via the overlay `images:` transformer | the release's immutable `sha-<shortsha>` tag, quoted (D12) |
| Public hostname (TLS) | `__HOSTNAME__` | `ingress.yaml`, `configmap.yaml` | `autopen.example.com` |
| TLS issuer | `__TLS_ISSUER__` | `ingress.yaml` | `letsencrypt-prod` |
| Ingress class | `__INGRESS_CLASS__` | `ingress.yaml` | `ingress-nginx` |

Render the overlay first, then substitute every token in the rendered stream
(`envsubst`, or by hand; values that could parse as non-strings stay QUOTED — the render
emits them unquoted, D12). The committed files keep the tokens, so `kubectl apply` on an
unmodified render is expected to fail until substitution; gate P5 checks the
**substituted** copy with `kubectl apply --dry-run=client`.

### 3.2 The 7 manifests (pinned contents)

| File | Contents |
|---|---|
| `namespace.yaml` | the `__NAMESPACE__` Namespace |
| `configmap.yaml` | the 10 non-secret config vars (§3.4) |
| `secret.yaml` | the 3 secrets as placeholder values — **never real credentials in the repo** |
| `deployment.yaml` | `replicas: 1` (in-memory rate limiter must stay exact — REQ-1, OOS-13); liveness `/healthz` + readiness `/readyz` (REQ-44); resources 50m/64Mi requests, 500m/128Mi limits; non-root user; read-only root filesystem; `terminationGracePeriodSeconds: 30` (A-27) |
| `service.yaml` | ClusterIP, port 80 → container 8080 |
| `ingress.yaml` | TLS (`__TLS_ISSUER__` on `__HOSTNAME__`); routes **only** the public UI allowlist — `/`, `/login/callback`, `/requests`, `/logout`, `/static/style.css`, each `pathType: Exact`, no catch-all, no `defaultBackend`; `/metrics`, `/healthz`, `/readyz` have no rule, 404 at the edge, reachable in-cluster only (A-47 as ruled in t_60525905, A-23; Gate C C12 rework t_74e0a1c8). Any new public route needs its own `Exact` rule or it 404s at the edge (fails loud, never a silent ops leak) |
| `pdb.yaml` | `maxUnavailable: 1` — see §7 |

### 3.3 Apply and image delivery

```sh
# 1. Render the environment (the overlay is the entrypoint):
kubectl kustomize deploy/k8s/overlays/prod > /tmp/autopen.rendered.yaml

# 2. Substitute every token in the rendered stream (the §3.1 table — `envsubst` or by
#    hand; values that could parse as non-strings stay QUOTED, D12): __NAMESPACE__,
#    __GITHUB_APP_ID__, __GITHUB_CLIENT_ID__, the 3 Secret values (§3.4),
#    __TLS_ISSUER__, __INGRESS_CLASS__, __HOSTNAME__, __IMAGETAG__

# 3. Apply the substituted stream (gate command 11 = the dry-run of the substituted
#    copy):
kubectl apply --dry-run=client -f /tmp/autopen.substituted.yaml
kubectl apply -f /tmp/autopen.substituted.yaml
```

The no-substitute form `kubectl apply -k deploy/k8s/overlays/prod` is **validation-only**
while any token remains: it would apply literal `__TOKEN__` values (the secret values
never materialize in git).

The Deployment's pod spec references the `registry-pull` pull secret
(`imagePullSecrets`): for a private registry package, create it in the
namespace before the first apply (deploy/README.md §5). A kind cluster needs
no such secret — the image arrives via `kind load` and
`imagePullPolicy: IfNotPresent` means the kubelet never pulls a preloaded image.

The MVP has **no CD pipeline** (OOS-22); image publishing now runs in
`.github/workflows/container-image.yml` (build → publish
`ghcr.io/gigawhat/autopen` on merge to `main`), and deploys stay the
local or kind cluster: build the image (gate command 10, `docker build -t autopen:dev .`),
tag it `local/app:dev`, load it into the cluster (e.g. `kind load docker-image`), and set
the rendered `image:` line to `"local/app:dev"` in place of
`ghcr.io/gigawhat/autopen:__IMAGETAG__` (the kind flow, design note D9).

Environment values, the out-of-band Secrets, and image pinning for all of this are
documented in [deploy/README.md](deploy/README.md).

TLS is mandatory end to end: the session and OAuth-state cookies are `Secure` (REQ-36, A-42),
so `__HOSTNAME__` must resolve to the Ingress with a valid certificate from `__TLS_ISSUER__`,
and it must be the exact host in the App's registered callback URL (§1.2).

**Not in the MVP (operator-relevant):** no Helm chart, NetworkPolicy, or ServiceMonitor/
PodMonitor CRDs — plain YAML only (OOS-21); no image publishing or release automation
(OOS-22); no multi-replica or HPA (OOS-13); no alerting of any kind (OOS-4); no user-facing
`/history` page (OOS-5). The full scope lists are in `docs/PRD.md` and
[docs/PLAN.md](docs/PLAN.md) §MVP Scope.

### 3.4 Configuration — the 14 vars (C2 contract)

The service validates every var at startup and **fails fast** (non-zero exit, clear message)
on any missing or invalid value (REQ-41/43). The 3 secrets go in the k8s **Secret**
(env-injected, never logged, never in URLs); the other 11 go in the **ConfigMap**.

| Var | Required | Default | In | Notes |
|---|---|---|---|---|
| `GITHUB_APP_ID` | yes | — | ConfigMap | the App ID from §1 (integer) |
| `GITHUB_APP_PRIVATE_KEY` | yes | — | **Secret** | PEM block, parseable RSA or ECDSA |
| `GITHUB_API_BASE` | no | `https://api.github.com` | ConfigMap | path `/` or `/api/v3`; GHES in §6 |
| `GITHUB_CLIENT_ID` | yes | — | ConfigMap | the App's Client ID |
| `GITHUB_CLIENT_SECRET` | yes | — | **Secret** | never logged, never in URLs |
| `PUBLIC_BASE_URL` | yes | — | ConfigMap | autopen's public HTTPS origin, e.g. `https://autopen.example.com` |
| `SESSION_KEY` | yes | — | **Secret** | base64 of **exactly 32 bytes** (e.g. `openssl rand 32 \| base64`) |
| `REQUIRE_AUTHOR` | no | `false` | ConfigMap | bool — restrict break-glass to the PR author |
| `PERMISSION_AFFILIATION` | no | `direct` | ConfigMap | `direct` \| `all` (case-insensitive; `all` is supported but not E2E-tested, A-8) |
| `ALLOW_DRAFTS` | no | `true` | ConfigMap | bool |
| `RATE_USER_PER_HOUR` | no | `5` | ConfigMap | integer ≥ 1 — per-user cooldown window |
| `RATE_REPO_PER_HOUR` | no | `20` | ConfigMap | integer ≥ 1 — per-repo incident-storm cap |
| `ADDR` | no | `:8080` | ConfigMap | valid `host:port` |
| `LOG_LEVEL` | no | `info` | ConfigMap | `debug` \| `info` \| `warn` \| `error` (case-sensitive) |

## 4. Code-owner caveat (REQ-8)

The success screen — and this runbook — always carry this **static** caveat:

> If the target branch requires code-owner approval, the autopen App's approval may not make
> the PR mergeable — the App is not a code owner.

It is shown unconditionally, not conditionally detected: detecting whether the target branch
actually has a code-owner requirement would need extra App permissions (against least
privilege, REQ-40) and counts as branch-protection/repo-settings management, which is out of
scope (OOS-6; A-22). Operational consequence: after a break-glass approval on a branch
protected by a code-owner requirement, the PR can remain unmergeable until a code owner
reviews. The author merges manually — autopen only approves, never merges (OOS-1).

## 5. Log pipeline — retention, immutability, HA (REQ-16/49, R7)

The service **produces** the audit trail; the cluster log pipeline **persists** it.

- **Flow (REQ-49):** `stdout → node log agent → log pipeline`. Every request — approved,
  denied, or errored — emits exactly one structured JSON event (`msg=break_glass`, the A-19
  field set) synchronously, and every log line carries `request_id`. The service itself
  persists nothing (OOS-3).
- **Retention ≥ 13 months (REQ-16):** configured **on the pipeline**, not the service. Set
  the pipeline's index lifecycle to at least 13 months and verify the policy is applied; the
  quarterly KPI-3 audit review (zero non-writer approvals) queries the pipeline.
- **Immutability (REQ-16, OOS-18):** events are append-only by construction — no code path in
  the service updates or deletes an event, and the service carries no tamper evidence
  (signing, hash chains) by design. Immutability is a pipeline property: use an append-only
  index, prevent index mutation/rewrite (ILM that deletes is retention, not tamper
  evidence), and protect the pipeline's credentials.
- **High availability (R7):** audit durability **equals** log-pipeline durability — if the
  pipeline drops logs, the audit trail has gaps. The tracked KPI is pipeline delivery
  **> 99.9 %** (KPI 4). Run the node log agents and the pipeline with the same
  high-availability treatment the platform gives any other high-value signal (replicated
  agents where the platform supports them; no single-writer choke point). The MVP itself has
  no alerting (OOS-4): pipeline availability is monitored by the platform's own
  observability, not by autopen.

## 6. GHES via `GITHUB_API_BASE` (A-16)

All GitHub endpoints derive from one variable — there is **no additional configuration**,
and this is the entire GHES support in the MVP (OOS-15: no GHES hardening beyond base URL
+ host derivation).

| `GITHUB_API_BASE` | Web host (OAuth + PR URLs) | GraphQL endpoint |
|---|---|---|
| `https://api.github.com` (default) | `https://github.com` | `https://api.github.com/graphql` |
| `https://<host>/api/v3` | `https://<host>` | `https://<host>/api/graphql` |

Rules:

- The config validator accepts only an **https** URL whose path is `/` or `/api/v3` (C2).
- A submission's PR URL must have a host that **exactly equals** the derived web host
  (A-16/A-43): on a GHES at `https://ghes.example.com`, the form accepts
  `https://ghes.example.com/{owner}/{repo}/pull/{n}` and nothing else.
- To serve GHES: create the App on the GHES instance (§1), register the callback URL on the
  GHES web host, install on the target repos (§2), set
  `GITHUB_API_BASE=https://<host>/api/v3` in the ConfigMap, and deploy with TLS as in §3.

## 7. Node drain and the PDB (A-28)

The Deployment runs **1 replica** with a PodDisruptionBudget of **`maxUnavailable: 1`**.

- **Why `maxUnavailable`, not `minAvailable: 1`:** with a single replica, `minAvailable: 1`
  would block node drains forever. `maxUnavailable: 1` satisfies the PRD's PDB item while
  letting drains complete (A-28).
- **Expected behavior during a node drain:** the sole replica is evicted and there is a
  **brief outage** until it reschedules on another node — accepted under R5. In-flight
  requests drain within the 25 s in-app graceful-shutdown timeout;
  `terminationGracePeriodSeconds: 30` (A-27) covers it, so the pod terminates cleanly.
- Cooldown state is in-memory and resets on restart (R5): worst case is a short window with
  no per-user/per-repo cooldowns; the GitHub-side staleness check remains the primary
  idempotency control.
- Audit history is **unaffected** by drains, restarts, or rollouts: events live in the log
  pipeline (append-only, §5) and never participate in rollback. The deployment rollback is
  `kubectl rollout undo deployment/autopen -n <namespace>` + re-apply the prior manifest
  revision (gate P5 rollback) — or, for the Kustomize flow, re-apply the rendered stream
  with the previous release's `__IMAGETAG__` value (`deploy/README.md` §4).

## 8. Accepted risks and limits

- **Abuse (R3, accepted):** any user with at least write access may self-approve a risky PR
  (PRD decision D1, `REQUIRE_AUTHOR=false` default). The accepted mitigations are the public
  review body on the PR (requester, reason, request ID, `🚨 break-glass` marker) and the
  complete audit trail via the log pipeline (§5). There are no further abuse controls in the
  MVP (OOS-14).
- **In-memory rate limiter (R5):** cooldown windows reset on pod restart/reschedule and are
  exact only because `replicas: 1`; worst case is a brief window without cooldowns, bounded
  by the GitHub-side staleness check (§7).
- **Self-monitoring only (OOS-4, OOS-16):** `/metrics` is infra observability — no alerting,
  no break-glass dashboards, no queryable audit store inside the service; the pipeline is the
  audit query path (§5).
