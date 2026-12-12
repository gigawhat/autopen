# autopen — Kubernetes deployment

This directory holds the deploy-ready Kubernetes artifacts for the published
`ghcr.io/gigawhat/autopen` image, rendered with **Kustomize** (this phase's
rendering entrypoint — there is no Helm chart; OOS-21).

The tree is:

```
deploy/
├── README.md                 ← you are here
├── k8s/
│   ├── <7 flat manifests>    ← the MVP's sed-template set (namespace, configmap,
│   │                           secret, deployment, service, ingress, pdb). Kept
│   │                           for the runbook's __TOKEN__ substitution flow; they
│   │                           are NOT part of the kustomize render below.
│   ├── base/                 ← cluster-agnostic base (renders with only concrete values)
│   ├── components/           ← opt-in add-ons: pdb/, ingress/, hpa/
│   └── overlays/
│       ├── staging/          ← one overlay per real environment
│       └── prod/
```

- **`base/`** is a *template*: every value is concrete (no `__PLACEHOLDER__`
  tokens, no sentinels). It renders on its own for inspection/validation.
- **`overlays/<env>/`** are the *rendering entrypoints* — they layer
  environment-specific values onto the base. **Deploy an overlay, not the base.**
- The environments present here (`staging`, `prod`) are the ones that exist
  today; adding an overlay for a new environment is a scope decision, not a
  kustomize detail.

---

## 1. Render & validate (no cluster needed)

```sh
# Inspect what the base produces (5 resources, all concrete values):
kubectl kustomize deploy/k8s/base

# Inspect a full environment (7 resources):
kubectl kustomize deploy/k8s/overlays/staging
kubectl kustomize deploy/k8s/overlays/prod

# Schema-validate the rendered output (kubeconform, -strict):
kubectl kustomize deploy/k8s/base          | kubeconform -strict -summary
kubectl kustomize deploy/k8s/overlays/staging | kubeconform -strict -summary
kubectl kustomize deploy/k8s/overlays/prod   | kubeconform -strict -summary
```

`kubectl kustomize deploy/k8s/base` leaves **no** placeholders unresolved, and
kubeconform reports every resource valid.

## 2. Deploy

```sh
kubectl apply -k deploy/k8s/overlays/staging
# or
kubectl apply -k deploy/k8s/overlays/prod
```

Each overlay creates its own Namespace (`autopen-staging` / `autopen-prod`), so
there is nothing to pre-create. Watch the rollout:

```sh
kubectl -n autopen-staging rollout status deployment/autopen
```

### Before the first apply, create the two out-of-band Secrets

Neither is ever committed (REQ-41). The Deployment references the Secret
`autopen` and the pull secret `ghcr-pull`; both must exist in the target
namespace first.

```sh
NS=autopen-staging   # or autopen-prod

# 1) Application secrets (3 values). SESSION_KEY is base64 of exactly 32 bytes;
#    GITHUB_APP_PRIVATE_KEY is the PEM block from the GitHub App (runbook §1.5).
kubectl create secret generic autopen -n "$NS" \
  --from-file=GITHUB_APP_PRIVATE_KEY=./app.pem \
  --from-literal=GITHUB_CLIENT_SECRET="***" \
  --from-literal=SESSION_KEY="$(openssl rand 32 | base64)"

# 2) GHCR pull secret for the private registry (the overlay's imagePullSecrets).
kubectl create secret docker-registry ghcr-pull -n "$NS" \
  --docker-server=ghcr.io \
  --docker-username="<ghcr-username>" \
  --docker-password="<ghcr-pat-or-token>"
```

Then set the two required, non-secret identifiers in the overlay's
`patches/config.yaml` (they are sentinels until you replace them):

```
GITHUB_APP_ID:      "<the App ID from runbook §1>"
GITHUB_CLIENT_ID:   "<the App's OAuth Client ID>"
```

## 3. Pinning an image

The image reference convention (single source of truth:
`docs/notes/container-image.md`) is `ghcr.io/gigawhat/autopen` with tags
`sha-<shortsha>` (immutable, every merge to `main`) and `latest` (main head).

- **base** tracks `latest`.
- **staging** tracks `latest` by default; **prod** ships with a `sha-0000000`
  sentinel that you must replace with the release's immutable tag.

To roll a specific build, set `newTag` in the overlay's `images:` block:

```yaml
# deploy/k8s/overlays/prod/kustomization.yaml
images:
  - name: ghcr.io/gigawhat/autopen
    newTag: sha-1a2b3c4   # the sha-<shortsha> of the release you are rolling
```

…then `kubectl apply -k deploy/k8s/overlays/prod`. The rolling-update strategy
(`maxSurge: 1, maxUnavailable: 0`) swaps replicas without dropping capacity.

## 4. Rollback

```sh
# Undo the most recent deployment revision (fastest):
kubectl -n autopen-prod rollout undo deployment/autopen
kubectl -n autopen-prod rollout status  deployment/autopen

# …or roll back to a specific past revision:
kubectl -n autopen-prod rollout history deployment/autopen
kubectl -n autopen-prod rollout undo deployment/autopen --to-revision=N

# …or, declaratively, re-apply the overlay with the previous image tag:
#   (edit newTag back to the last-known-good sha-<shortsha>, then)
kubectl apply -k deploy/k8s/overlays/prod
```

## 5. Configuration — where the 13 vars live

The service validates all 13 vars at startup and fails fast on any missing or
invalid value (C2 contract; the table of record is `docs/runbook.md` §3.4).

| Location | Vars |
|---|---|
| `base/` ConfigMap `autopen` (concrete defaults) | `GITHUB_API_BASE`, `REQUIRE_AUTHOR`, `PERMISSION_AFFILIATION`, `ALLOW_DRAFTS`, `RATE_USER_PER_HOUR`, `RATE_REPO_PER_HOUR`, `ADDR`, `LOG_LEVEL` |
| `overlays/<env>/patches/config.yaml` (required, no default) | `GITHUB_APP_ID`, `GITHUB_CLIENT_ID` |
| out-of-band Secret `autopen` (never committed) | `GITHUB_APP_PRIVATE_KEY`, `GITHUB_CLIENT_SECRET`, `SESSION_KEY` |

All are injected via the container's `envFrom` (ConfigMap + Secret refs).

## 6. Optional add-ons (components)

| Component | Enabled in | Notes |
|---|---|---|
| `components/pdb` | staging, prod | `maxUnavailable: 1` (A-28; safe with 1 replica) |
| `components/ingress` | staging, prod | TLS; routes **only** the 5 public UI paths, each `pathType: Exact` (A-47). `/metrics`, `/healthz`, `/readyz` have no rule → 404 at the edge, in-cluster only (A-23). |
| `components/hpa` | **none** | OOS-13: in-memory rate limiter — pinned to `minReplicas: maxReplicas: 1` (a no-op) until the v1.1 shared-store limiter. Do not enable or raise `maxReplicas`. |

Enable an add-on in an overlay by adding its directory to `resources:`.

## 7. The seven flat manifests (legacy flow)

`deploy/k8s/{namespace,configmap,secret,deployment,service,ingress,pdb}.yaml`
are the MVP's plain-YAML set with `__UPPER_SNAKE_PLACEHOLDER__` tokens (runbook
§3.1). They are applied via token substitution (`envsubst`/hand), **not** via
kustomize, and are a separate, pre-existing artifact. The kustomize tree above
is the new rendering entrypoint; do not mix the two flows for one deployment.
