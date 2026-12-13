# autopen — Kubernetes deployment

This directory holds the deploy-ready Kubernetes artifacts for the published
`ghcr.io/gigawhat/autopen` image, rendered with **Kustomize** (this phase's
rendering entrypoint — there is no Helm chart; OOS-21).

The tree is:

```
deploy/
├── README.md                  ← you are here
└── k8s/
    ├── namespace.yaml  configmap.yaml  secret.yaml  deployment.yaml
    │   service.yaml  ingress.yaml  pdb.yaml
    │                       ← the MVP's seven flat sed-template manifests (runbook
    │                         §3.1): kept for that substitution flow; they are NOT
    │                         part of the kustomize render below
    ├── base/
    │   ├── kustomization.yaml ← the seven resources + the namespace: directive that
    │   │                        replaces the per-file fields; tokens, no transformers
    │   └── namespace.yaml  configmap.yaml  secret.yaml  deployment.yaml
    │       service.yaml  ingress.yaml  pdb.yaml   ← the seven flat files per §3.4
    └── overlays/
        └── prod/              ← the only overlay (one environment exists; adding
            ├── kustomization.yaml   one is a scope decision, not a kustomize detail)
            └── patches/namespace.yaml  patches/ingress.json
```

- **`base/`** is a *template*, never a deployable unit: it renders the seven
  objects with every cluster-specific value as a `__TOKEN__` (the `namespace:`
  directive replaces the per-file fields; the base carries no `images:`
  transformer — the canonical image name + tag pin live in the prod overlay,
  ruling t_a806808d D9′). It renders for inspection/validation only.
- **Deploy an overlay, not the base.** `deploy/k8s/overlays/prod` is the single
  deployable unit for the one environment that exists.

---

## 1. Render & validate (no cluster needed)

```sh
# Inspect the base (7 resources, all token values):
kubectl kustomize deploy/k8s/base

# Inspect the deployable environment (7 resources; the image line is now
# ghcr.io/gigawhat/autopen:__IMAGETAG__ — the only difference vs the base):
kubectl kustomize deploy/k8s/overlays/prod

# Schema-validate the rendered stream (kubeconform, -strict):
kubectl kustomize deploy/k8s/overlays/prod | kubeconform -strict -summary -
```

The same trees are also gated by the C14 toolchain (`docs/k8s-validation.md`:
`scripts/validate-k8s.sh` + `scripts/parity-diff.sh`, landing with the kustomize
migration). The no-substitute form `kubectl apply -k deploy/k8s/overlays/prod`
is **validation-only** while any token remains: it would apply literal
`__TOKEN__` values (the secret values never materialize in git). The operator
path is render → substitute → `kubectl apply -f` below.

## 2. Deploy (prod)

```sh
# 1. Render the prod overlay:
kubectl kustomize deploy/k8s/overlays/prod > /tmp/autopen.rendered.yaml

# 2. Substitute every token in the rendered stream (runbook §3.1 — envsubst or
#    by hand; values that could parse as non-strings stay QUOTED, D12):
#      __NAMESPACE__  __GITHUB_APP_ID__  __GITHUB_CLIENT_ID__
#      __GITHUB_APP_PRIVATE_KEY__  __GITHUB_CLIENT_SECRET__  __SESSION_KEY__
#      __TLS_ISSUER__  __INGRESS_CLASS__  __HOSTNAME__  __IMAGETAG__
#    (__IMAGETAG__ = the release's immutable tag, §3; the canonical table for the
#    others is docs/runbook.md §3.1 + §3.4)

# 3. Apply the substituted stream (dry-run first):
kubectl apply --dry-run=client -f /tmp/autopen.substituted.yaml
kubectl apply -f /tmp/autopen.substituted.yaml

# 4. Watch the rollout (<namespace> = the value you substituted for __NAMESPACE__):
kubectl -n <namespace> rollout status deployment/autopen
```

The rendered stream already contains the Namespace object and the Secret
`autopen` (its values substituted in step 2) — nothing else to pre-create. If
the GHCR package is private, create the pull secret from §5 first.

## 3. Pinning an image (the `__IMAGETAG__` substitution)

The prod overlay resolves the base's untagged `__REGISTRY__/__IMAGE__` token to
the canonical image:

```yaml
# deploy/k8s/overlays/prod/kustomization.yaml
images:
  - name: __REGISTRY__/__IMAGE__
    newName: ghcr.io/gigawhat/autopen
    newTag: __IMAGETAG__
```

so the rendered image line is `ghcr.io/gigawhat/autopen:__IMAGETAG__`. To roll
a specific release, substitute `__IMAGETAG__` with that release's **immutable
`sha-<shortsha>` tag** — the tag `.forgejo/workflows/container-image.yml`
publishes on every merge to `main` — then apply per §2 (quoted, D12). The
mutable `latest` tag is never tracked in this tree, and `:latest` is a blocking
C14 failure (`no-latest-image`), so every apply rolls a named, immutable build.

## 4. Rollback (runbook §7)

```sh
# Fastest — undo the most recent revision:
kubectl rollout undo deployment/autopen -n <namespace>
kubectl -n <namespace> rollout status deployment/autopen

# …or a specific past revision:
kubectl -n <namespace> rollout history deployment/autopen
kubectl rollout undo deployment/autopen --to-revision=N -n <namespace>
```

…or declaratively: re-apply the rendered stream with the previous release's
`__IMAGETAG__` value (§2). The audit trail is unaffected by rollbacks: events
live in the log pipeline, never in the deployment (runbook §5/§7).

## 5. Secrets

Both kinds never live in git (REQ-41).

**Application secrets — required, substituted into the render.** The base
renders Secret `autopen` with three `__…__` placeholder values; substitute the
real values in the rendered stream per §2 step 2. `GITHUB_APP_PRIVATE_KEY` is
the PEM block from the GitHub App (runbook §1.5); `SESSION_KEY` is base64 of
exactly 32 bytes (e.g. `openssl rand 32 | base64`) — already base64, do not
re-encode.

**Registry pull secret — optional hardening, created per environment.** If the
`gigawhat/autopen` GHCR package is private, create a pull secret in the target
namespace **out-of-band**. It is not referenced by any manifest in this tree
(a missing secret would break kind applies); wiring it into the overlay is the
post-merge hardening change, not this one:

```sh
kubectl create secret docker-registry ghcr-pull -n <namespace> \
  --docker-server=ghcr.io \
  --docker-username="<ghcr-username>" \
  --docker-password="<ghcr-pat-or-token>"
```

The same treatment applies to a ServiceAccount: if your environment needs one,
create it per environment out-of-band until the hardening change wires it into
the overlay — the pod spec already sets `automountServiceAccountToken: false`,
so no token is handed to the app in the meantime.

## 6. Configuration — where the 13 vars live

The service validates all 13 vars at startup and fails fast on any missing or
invalid value (C2 contract; the table of record is `docs/runbook.md` §3.4).

| Location (in the render) | Vars |
|---|---|
| ConfigMap `autopen` — concrete defaults | `GITHUB_API_BASE`, `REQUIRE_AUTHOR`, `PERMISSION_AFFILIATION`, `ALLOW_DRAFTS`, `RATE_USER_PER_HOUR`, `RATE_REPO_PER_HOUR`, `ADDR`, `LOG_LEVEL` |
| ConfigMap `autopen` — tokens, substituted out-of-band | `GITHUB_APP_ID`, `GITHUB_CLIENT_ID` |
| Secret `autopen` — tokens, substituted out-of-band | `GITHUB_APP_PRIVATE_KEY`, `GITHUB_CLIENT_SECRET`, `SESSION_KEY` |

All are injected via the container's `envFrom` (ConfigMap + Secret refs).

## 7. The seven flat manifests (legacy flow)

`deploy/k8s/{namespace,configmap,secret,deployment,service,ingress,pdb}.yaml`
are the MVP's plain-YAML set with `__UPPER_SNAKE_PLACEHOLDER__` tokens (runbook
§3.1), applied via token substitution (`envsubst` or by hand) — not via
kustomize. They are the pre-existing artifacts of the MVP's deploy flow, and
they are kept for it; the kustomize tree above is this phase's rendering
entrypoint. Do not mix the two flows for one deployment.
