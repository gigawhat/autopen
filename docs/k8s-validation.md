# k8s Manifest Validation Strategy & Quality Gates (C14)

> Post-MVP phase. Defines exactly how the CI workflow validates the Kubernetes
> manifests **once rendered by Kustomize**, so the implementation task can wire it
> up mechanically. All artefacts here are component **C14** (rendering &
> validation toolchain); this document is authored by `t_31a249e5`.
>
> **Scope boundary.** This card owns `scripts/*` and `test/k8s-baseline/*` and this
> document. It does **not** own `deploy/**` (C10), `.forgejo/workflows/**` (C12),
> `.gitignore` (O-3b delegate to `t_eb84c0e4`), or `docs/PLAN.md` (rule 10). The
> CI job that *runs* these scripts is C12's file; this spec hands it the exact
> commands, pins and expected exit codes (§7).

## 1. What is gated

For every environment (base + each overlay) the rendered manifest set must be:

1. **Renderable** — `kustomize build` succeeds (a kustomize error is a gate failure).
2. **Schema-valid** — every resource matches the pinned Kubernetes JSON schema under
   `-strict` (unknown/misspelled fields, missing required fields ⇒ fail).
3. **Policy-clean** — no *blocking* policy finding (§4); *advisory* findings are
   reported but never fail the gate.

The same entrypoint runs **locally** and in **CI** (§3), so a developer sees
exactly the same verdict as the merge gate — no "works on my machine" divergence.

## 2. Toolchain (pinned, download-only)

The Forgejo runner image ships **git + curl only** (no sudo/apt). CI therefore
downloads each **single static binary** into the workspace and prepends it to
`PATH`; every download is **sha256-verified** against the digest below before use.
No `latest`, no package manager. Locally the same names resolve from `PATH`
(e.g. homebrew) and the scripts accept either.

| Tool          | Pinned   | Role                                  | Install (linux-amd64)                                              |
|---------------|----------|---------------------------------------|--------------------------------------------------------------------|
| `kustomize`   | `v5.8.1` | render (`kustomize build <overlay>`)  | archive `…/kustomize_v5.8.1_linux_amd64.tar.gz`                     |
| `kubeconform` | `v0.8.0` | schema (`-strict -kubernetes-version`) | `…/kubeconform-linux-amd64.tar.gz`                                  |
| `yq`          | `v4.54.3`| YAML→JSON (canonicalization + policy) | `…/yq_linux_amd64` (single binary)                                  |
| `jq`          | `v1.7.1` | JSON canonicalization + assertions    | `…/jq-linux-amd64` (single binary)                                  |
| `kube-linter` | `v0.8.3` | **advisory-only** lint (§4)           | `…/kube-linter-linux` (single binary)                               |

**sha256 (linux-amd64 binary)** — verified by download + `sha256sum`:

| Tool          | Binary sha256                                          |
|---------------|--------------------------------------------------------|
| `kustomize`   | `f7b1605aa5143e0dcbd754a4d43c47ad7a560c540b1356b064d69fe236164494` |
| `kubeconform` | `457722b36e98d7bdbc91525e594951ef5d7ea3a29da2d13b9b28a2fb8a5097b7` |
| `yq`          | `129534601871538efe0ba4c5e62a34fb1d5f469bcb975c4fddeb467d82974973` |
| `jq`          | `5942c9b0934e510ee61eb3e30273f1b3fe2590df93933a93d7c58b81d19c8ff5` |
| `kube-linter` | `618d299a3e2839c8ca9d86fce0db617be0fba41f0fecbbbfb7fbf1c04299fae1` |

Archive digests (for the `.tar.gz` releases): `kustomize` `029a7f0f4e1932c52a0476cf02a0fd855c0bb85694b82c338fc648dcb53a819d`; `kubeconform` `9bc2bffbf71f261128533edaf912153948b7ff238f9a531ae6d34466ec287883`.

**Kubernetes schema version:** `1.37.0` (full `x.y.z` — kubeconform rejects a bare
`1.37`). Matches the target cluster (§2 of the phase plan / A-47) and the bundled
`kubectl` v1.37. Set via `AUTOPEN_K8S_VERSION`; the scripts default to `1.37.0`.

**Why these tools / why this split.** `kustomize` is the renderer the migration
produces. `kubeconform -strict` is the authoritative schema gate. The **policy
layer is a deterministic `yq | jq` assertion pipeline** rather than `kube-linter`
because: (a) `kube-linter` reports *every* finding as an error with no per-check
severity, so its broad check set (e.g. `latest-tag` blocking untagged images,
`pdb-unhealthy-pod-eviction-policy`) is **not** day-one-achievable on the MVP
manifests; (b) a `jq` pipeline gives an explicit **blocking vs advisory** split per
assertion with zero false-positives on the current set. `kube-linter` is retained
as an **optional advisory** layer (§4.3) for broader best-practice visibility.
`yq` is used only for its reliable `YAML→JSON` translation (`-o=json`); all
structural logic lives in `jq`.

## 3. Validation matrix & entrypoint

Single entrypoint: **`scripts/validate-k8s.sh`** (also `render-k8s.sh`,
`parity-diff.sh`, shared `_k8s.sh`; jq filters `k8s-policy.jq`,
`k8s-canonical.jq`). It validates **every overlay independently** and fails the
job if any fails.

**Target discovery.** `validate-k8s.sh [overlay-or-dir …]`:

- **Explicit** dirs are validated one-by-one.
- With **no args**, it validates every `kustomization.yaml|yml` under the deploy
  dir (`AUTOPEN_K8S_DIR`, default `deploy/k8s`) — i.e. the base **and** every
  overlay, each rendered and checked independently.
- **Pre-migration** (no kustomization exists yet) it falls back to validating the
  raw manifest dir (`deploy/k8s/*.yaml`) directly — this is what makes the gate
  runnable *today*, before the base/overlay layout lands.

Per target the pipeline is: `k8s_render` → `kubeconform -strict` → `k8s_policy`.
A kustomize overlay renders via `kustomize build` (standalone) or `kubectl
kustomize <dir>` (kubectl ≥1.29 form — **no** `build` subcommand); a dir of raw
manifests is joined with `---` as a passthrough.

## 4. Policy assertions (blocking vs advisory)

Implemented in `scripts/k8s-policy.jq` (runs on the canonical JSON of the render).
**Blocking** findings fail the gate; **advisory** findings are printed and never
fail it — the split that keeps the gate green on day one while still flagging
regressions. The current MVP base yields **0 blocking, 0 advisory** (§8).

### 4.1 Blocking (fail the gate)

| Rule                 | Asserts                                                    | Maps to req. |
|----------------------|-----------------------------------------------------------|--------------|
| `no-latest-image`    | no container image ends in `:latest`                        | 1            |
| `resource-reqs-limits` | every container sets cpu+memory **request and limit**      | 2            |
| `no-liveness-probe`  | every container has a `livenessProbe`                      | 3            |
| `no-readiness-probe` | every container has a `readinessProbe`                     | 3            |
| `privileged-container` | no `securityContext.privileged: true`                      | 4            |
| `host-network`       | no pod-level `hostNetwork: true`                            | hardening    |
| `hardcoded-secret`   | Secret `stringData`/`data` values stay `__PLACEHOLDER__`    | 5            |

Notes: `no-latest-image` keys on `:latest` specifically (not untagged), so the MVP's
untagged `__REGISTRY__/__IMAGE__` placeholder passes on day one while a hardcoded
`…:latest` still fails. `hardcoded-secret` accepts only values matching
`^__[A-Z0-9_]+$` (the REQ-41 placeholder convention); a real credential fails.
Workloads covered: Deployment, StatefulSet, DaemonSet, CronJob (the container path
differs for CronJob — handled).

### 4.2 Advisory (reported, never fail)

| Rule               | Asserts                                                    |
|--------------------|-----------------------------------------------------------|
| `read-only-root-fs`| container sets `securityContext.readOnlyRootFilesystem: true` |
| `allow-priv-esc`   | container sets `securityContext.allowPrivilegeEscalation: false` |
| `run-as-non-root`  | pod sets `securityContext.runAsNonRoot: true`              |

### 4.3 Optional advisory lint (kube-linter)

`kube-linter` may be run for broader best-practice coverage. Because it cannot
express per-check severity, CI runs it **advisory-only**: capture and print its
output, but **do not** let its exit code fail the gate. It is off by default; the
deterministic `jq` pipeline above is the actual gate.

## 5. Render-parity regression check

Proves the bare-YAML→Kustomize migration is **behavior-preserving**. Implemented in
`scripts/parity-diff.sh <baseline-multi-doc-yaml> <overlay-or-dir>`.

**Baseline capture.** The pre-migration manifest set is snapshotted **now** (before
the files move) into `test/k8s-baseline/`. For the MVP there is one environment:
`test/k8s-baseline/base.yaml` — the seven raw manifests
(`configmap, deployment, ingress, namespace, pdb, secret, service`) joined as a
multi-doc file. Each further environment captures its own
`test/k8s-baseline/<env>.yaml` at the moment that environment is migrated.

**Normalization.** Both sides are run through the *same* canonical form
(`scripts/k8s-canonical.jq`, applied as `yq -o=json <file> | jq -S -s`):

1. drop API-server/volatile fields (`status`, `metadata.creationTimestamp`, `.uid`,
   `.resourceVersion`, `.generation`, `.selfLink`, `.managedFields`);
2. drop null-valued keys (absent ≡ explicit-null);
3. sort object keys (`jq -S`) and sort documents by `(apiVersion, kind, name)`.

Sorting by identity makes file order and `kustomize build` ordering irrelevant;
the field drops make a cluster-captured snapshot comparable to source. A selector
or label mutation cannot be hidden by reordering — it survives canonicalization and
appears in the diff.

**Verdict.** `diff` of the two canonical forms. Empty ⇒ **parity holds** (exit 0).
Any difference ⇒ **a behavior change slipped into the migration** (exit 1, diff
printed). Verified: the MVP base render is byte-identical to the baseline after
canonicalization, and a `matchLabels` change produces a non-empty diff (§8).

**Lifecycle.** The baseline is a **migration-only** fixture — it is not a
permanent test fixture. It was **archived** (deleted) once the merged Kustomize
layout passed parity in CI: PR #5 landed on `main` (`f4398f4`) and the
`validate-k8s-manifests` parity step ran green on the merged layout (independent
review `t_c95d53df` confirmed baseline↔base parity rc=0, 100% byte-identical
after canonicalization). With the baseline absent, the CI parity step takes its
documented no-op path — it prints
`test/k8s-baseline/base.yaml absent (post-migration archive) — parity check
skipped` and the job passes without parity — so the gate still enforces render,
schema, and policy on every merge. (O-4: `test/k8s-baseline/*` is C14-mapped, so
its removal is in-card; no File Ownership Map change is needed.) Future
environments still capture their own `test/k8s-baseline/<env>.yaml` at the moment
they migrate, per the baseline-capture rule above.

## 6. Failure ergonomics

On any failure `validate-k8s.sh` prints, for the offending target: the **rendered
YAML** (indented) and the **validator output** (kubeconform or the policy finding
list), so the cause is visible without re-running. Rendered manifests are also
written to `$AUTOPEN_K8S_RENDERED_DIR` (set by CI) and uploaded as a **build
artifact** for post-mortem. (The `.gitignore` entry for that dir is owned by
`t_eb84c0e4` per O-3b — not by this card.)

**Exit-code contract** (what the CI job asserts):

| Code | Meaning                                                              |
|------|----------------------------------------------------------------------|
| `0`  | all targets rendered, schema-valid, zero blocking policy findings     |
| `1`  | at least one blocking failure (schema error **or** blocking finding)  |
| `2`  | tooling/usage error (missing tool, unrenderable input, parse error)   |

## 7. CI wiring handoff (to `t_eb84c0e4` / C12)

`.forgejo/workflows/ci.yml` is **C12's** file — this card does not edit it. The
gate is a new job that, after the existing bootstrap pattern (git+curl runner,
sha256-verified downloads into `.bin`), runs:

```sh
mkdir -p .bin && chmod +x .bin/*                       # after curl'ing the §2 binaries
export PATH="$PWD/.bin:$PATH"
export AUTOPEN_K8S_VERSION=1.37.0
export AUTOPEN_K8S_RENDERED_DIR="$GITHUB_WORKSPACE/rendered"
make validate-k8s        # or: ./scripts/validate-k8s.sh   (validates all overlays)
# parity (migration PRs only):
./scripts/parity-diff.sh test/k8s-baseline/base.yaml deploy/k8s/base
```

Expected: the `validate-k8s` step exits `0` on green; a non-zero (`1` or `2`)
fails the job. Rendered output under `rendered/` is uploaded as an artifact on
failure (O-3b grants the `.gitignore` entry). The optional `kube-linter` advisory
run (§4.3) prints output but is non-blocking.

## 8. Verification record (run on the real MVP manifests, host-verified)

Executed against the seven `deploy/k8s/*.yaml` manifests and a captured baseline:

- `validate-k8s.sh deploy/k8s` → `rendered 7 / schema OK / policy OK (0 advisory)` → **exit 0**.
- `validate-k8s.sh <7-res kustomize base>` (kustomize render path) → **exit 0**.
- `validate-k8s.sh <overlay with :latest+privileged+no-probes+no-res>` → `5 blocking, 3 advisory` → **exit 1**.
- `validate-k8s.sh <overlay with unknown field>` → kubeconform `-strict` rejects it → **exit 1**.
- `parity-diff.sh test/k8s-baseline/base.yaml deploy/k8s` → **empty diff, exit 0** (parity holds); a `matchLabels` mutation → non-empty diff, **exit 1**.

The gate is therefore **achievable on day one** (green on the current MVP) and
**enforcing** (red on each regression class).

## 9. Files (all C14)

| Path                          | Purpose                                                    |
|-------------------------------|------------------------------------------------------------|
| `scripts/_k8s.sh`             | shared: tool resolution, render, canonical, policy         |
| `scripts/k8s-policy.jq`       | blocking + advisory assertion pipeline                     |
| `scripts/k8s-canonical.jq`    | parity normalization filter                                |
| `scripts/render-k8s.sh`       | render one overlay/dir to multi-doc YAML                   |
| `scripts/validate-k8s.sh`     | **entrypoint** (render+schema+policy, exit 0/1/2)          |
| `scripts/parity-diff.sh`      | render-parity regression check                             |
| `test/k8s-baseline/base.yaml` | ~~captured pre-migration manifest set (migration-only)~~ — archived post-migration (§5); the row is retained as the O-4 mapping record for the deletion |
| `docs/k8s-validation.md`      | this document                                              |
