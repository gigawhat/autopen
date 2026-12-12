# Kustomize Migration — Inventory and Target Layout

**Status:** planning artefact (File Ownership Map rule O-2). Owned by **t_a506fae7**
(platform-engineer); **frozen for all other cards** once landed (map row, PR #3 @
`f285731`). `t_e821ff9e` may append a short *Deviations* section in the same commit as
the layout change it deviates from — never a rewrite of this inventory. If this note's
target tree contradicts the `deploy/k8s/base` / `deploy/k8s/overlays/<env>` shape pinned
in `docs/PLAN.md` §File Ownership Map, the map wins and the discrepancy escalates to a
planner card — it is not silently resolved here.

**Author / date / branch:** t_a506fae7 · 2026-12-11 · `feat/kustomize-deploy`
(based on `origin/main` @ `f285731`; this commit is **docs-only — no manifest content is
changed in this task**).

**Consumers:** `t_e821ff9e` (implements the migration against §3–§5), `t_31a249e5`
(validation spec `docs/k8s-validation.md` — reads §4/§6/§8), `t_eb84c0e4` (CI wiring —
§5 row 5, §8 R1), `t_c95d53df` (review). Branch discipline: one branch, one PR
(orchestrator `t_859ca62b`); collision rule 8 orders `feat/kustomize-deploy` against
`feat/container-image` (§8 R8).

---

## 1. Current state (`origin/main` @ `f285731`)

### 1.1 Manifest inventory — the seven files

All cluster-specific values are `__UPPER_SNAKE_PLACEHOLDER__` tokens (A-47); the
canonical token table is runbook §3.1. "Applies to" = every environment that exists
(§2: exactly one today).

| File | Kind | Name | apiVersion | Namespace | Environment-specific values (tokens) | Contract refs |
|---|---|---|---|---|---|---|
| `deploy/k8s/namespace.yaml` | Namespace | `__NAMESPACE__` | `v1` | — (cluster-scoped) | its own name | A-27 |
| `deploy/k8s/configmap.yaml` | ConfigMap | `autopen` | `v1` | `__NAMESPACE__` | `GITHUB_APP_ID`, `GITHUB_CLIENT_ID` values; the other 8 keys carry shared real defaults | REQ-43 (C2 13-var contract) |
| `deploy/k8s/secret.yaml` | Secret | `autopen` | `v1` | `__NAMESPACE__` | all 3 `stringData` values (`GITHUB_APP_PRIVATE_KEY`, `GITHUB_CLIENT_SECRET`, `SESSION_KEY`) — **placeholders only, never real material** (REQ-41) | REQ-2, REQ-41 |
| `deploy/k8s/deployment.yaml` | Deployment | `autopen` | `apps/v1` | `__NAMESPACE__` | image `__REGISTRY__/__IMAGE__`; everything else shared (replicas 1, selector, probes, resources 50m/64Mi–500m/128Mi, non-root, RO rootfs, 30 s grace) | REQ-1, REQ-44, A-27, A-29 |
| `deploy/k8s/service.yaml` | Service | `autopen` | `v1` | `__NAMESPACE__` | none (ClusterIP 80→8080, all shared) | REQ-42 |
| `deploy/k8s/ingress.yaml` | Ingress | `autopen` | `networking.k8s.io/v1` | `__NAMESPACE__` | `__HOSTNAME__` (×2), `__TLS_ISSUER__`, `__INGRESS_CLASS__`; the 5-path Exact allowlist is shared contract | A-47, A-23, REQ-42/35 |
| `deploy/k8s/pdb.yaml` | PodDisruptionBudget | `autopen` | `policy/v1` | `__NAMESPACE__` | none (`maxUnavailable: 1` is valid for any 1-replica environment) | A-28 |

Referenced but **not shipped** (no manifest exists for them): `autopen-tls` (created by
cert-manager for the ingress TLS secret name), a registry pull secret (container-image
phase, §3.3 D9), the cluster log pipeline (external, runbook §5).

### 1.2 What does NOT exist (audit results)

- **No HPA, no RBAC objects, no NetworkPolicy, no ServiceMonitor/PodMonitor or any CRD**
  (OOS-21: plain YAML only; multi-replica/HPA is OOS-13).
- **No Helm chart, no Docker Compose, no `.github/`** (Forgejo Actions is the CI surface,
  A-30; a chart tree is an *absent path* in the map — creating one is a defect).
- **No `deploy/README.md`, no `scripts/`, no `deploy/k8s/base|overlays|components`** —
  the kustomize tree does not exist yet anywhere (`feat/container-image` @ `7b39ab8`
  carries the Dockerfile/`.dockerignore`/handoff-note work only; its `deploy/k8s/` is
  still the seven flat files).
- **No kustomize/kubeconform/envsubst/sed automation anywhere in the repo** (verified:
  zero references in `.forgejo/workflows/ci.yml`, `Makefile`, `e2e/`, `test/`); no
  image-tag substitution logic — see §1.3.

### 1.3 Current mutation and rendering flow (today)

The operator **manually substitutes** the tokens in a scratch copy ("`envsubst`, or by
hand" — runbook §3.1), then `kubectl apply -f deploy/k8s/` (runbook §3.3). CI
(`.forgejo/workflows/ci.yml`: `golang` + gated `e2e` jobs) contains **no reference to
`deploy/k8s/` at all** — there is no CI-side sed/envsubst today; the "templating" this
migration replaces is that manual operator flow. Gate command 11
(`kubectl apply --dry-run=client -f deploy/k8s/`) checks the **substituted** copy and
was run against a reachable cluster (§8 R1 records that it cannot run clusterless on
kubectl v1.37).

---

## 2. Environments that actually exist (this inventory is the authority)

The map row `deploy/k8s/overlays/*/kustomization.yaml` delegates to this inventory:
*one overlay per environment that actually exists today; inventing one is a scope
change.* Evidence:

- **PRD** (contract of record): "deployed as a **single k8s Deployment**" (Proposed
  Solution); "Deployment: Kubernetes — single-replica stateless Deployment" (D3);
  "One Deployment, `replicas: 1`". The PRD contains **no environment concept at all** —
  no dev/staging/prod, no multi-cluster, no per-environment promotion (0 mentions).
- **AGENTS.md:** "deployed to k8s (1 replica)" — one deployment.
- **Runbook:** a single operator flow — one GitHub App, one Ingress hostname, one
  namespace, one apply (§3). "one App per environment" (§1) is a statement about how a
  *hypothetical* second deployment would be licensed, not evidence that one exists.
- **Repo artefacts:** one hostname token, one namespace token, all values tokenized; no
  per-environment file of any kind; no image promotion (OOS-22 held in the MVP).

**Conclusion: exactly one environment exists today — the single live break-glass
deployment** (a real GitHub App, TLS, real PRs — a production service by any
reasonable reading). Consequence: the target layout carries **exactly one overlay:
`deploy/k8s/overlays/prod/`**. No `dev`/`staging` overlays are created. If the operator
later stands up a second environment, the growth path is: new overlay + new GitHub App
(runbook §1) + map row via planner card — that is a future scope change, never a silent
overlay. Naming caveat: "prod" names the sole live environment; if the operator's
cluster is actually a development cluster, the directory rename is a one-line change
(the layout is unchanged).

---

## 3. Target layout

### 3.1 Exact file tree

```
deploy/k8s/
├── base/
│   ├── kustomization.yaml      (new — §3.2)
│   ├── namespace.yaml          (moved from deploy/k8s/, unchanged)
│   ├── configmap.yaml          (moved; −namespace field — §3.2)
│   ├── secret.yaml             (moved; −namespace field; else verbatim)
│   ├── deployment.yaml         (moved; −namespace field; image → canonical — D9)
│   ├── service.yaml            (moved; −namespace field; else verbatim)
│   ├── ingress.yaml            (moved; −namespace field; else verbatim)
│   └── pdb.yaml                (moved; −namespace field; else verbatim)
├── overlays/
│   └── prod/                   (the one environment that exists — §2)
│       ├── kustomization.yaml  (new — §3.2)
│       └── patches/
│           ├── namespace.yaml  (new — strategic-merge, sets the Namespace name)
│           └── ingress.json    (new — JSON 6902, host/issuer/ingress-class)
└── (no top-level kustomization.yaml — D11; no components/ — D10)
```

Tree shape is the map's (`base/`, `overlays/*/`, `components/`, conditional top-level
aggregator); this note instantiates it. `components/` and the top-level aggregator are
map-conditional rows and are **not created** by this phase (D10/D11).

### 3.2 New file contents (exact)

`deploy/k8s/base/kustomization.yaml`:

```yaml
apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
# The base renders exactly the current seven files: the `namespace:` directive below
# replaces the per-file `namespace: __NAMESPACE__` fields the flat files carry today,
# and touches only namespaced objects (the Namespace object is cluster-scoped — D3).
# No transformers in the base: it is the shared shape (D10).
resources:
  - namespace.yaml
  - configmap.yaml
  - secret.yaml
  - deployment.yaml
  - service.yaml
  - ingress.yaml
  - pdb.yaml
namespace: __NAMESPACE__
```

`deploy/k8s/overlays/prod/kustomization.yaml`:

```yaml
apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
resources:
  - ../../base
# One environment exists (§2). Today a token (out-of-band substituted per runbook
# §3.1); a real namespace goes here when known — single edit point, base untouched.
namespace: __NAMESPACE__
patches:
  - path: patches/namespace.yaml   # strategic-merge: self-identifies via kind+name
  - path: patches/ingress.json     # JSON 6902 requires an explicit target (D8/R2)
    target:
      kind: Ingress
      name: autopen
# Canonical image name per docs/notes/container-image.md ("every consumer must use
# exactly this name"). newTag tracks the default branch; pin sha-<shortsha> per
# release; local/kind flow = newName local/app + newTag dev (D9).
images:
  - name: ghcr.io/gigawhat/autopen
    newTag: latest
```

`deploy/k8s/overlays/prod/patches/namespace.yaml`:

```yaml
apiVersion: v1
kind: Namespace
metadata:
  name: __NAMESPACE__
```

`deploy/k8s/overlays/prod/patches/ingress.json` (JSON 6902; annotation key uses `~1`
for the `/`):

```json
[
  { "op": "replace", "path": "/metadata/annotations/cert-manager.io~1cluster-issuer", "value": "__TLS_ISSUER__" },
  { "op": "replace", "path": "/spec/ingressClassName", "value": "__INGRESS_CLASS__" },
  { "op": "replace", "path": "/spec/tls/0/hosts/0", "value": "__HOSTNAME__" },
  { "op": "replace", "path": "/spec/rules/0/host", "value": "__HOSTNAME__" }
]
```

The patch values equal the base values today (tokens) — a render no-op that fixes the
single per-environment edit point. When the environment's real values are known, they
land in **this patch** (and the `namespace:` field), never in the base.

### 3.3 Design decisions

| # | Decision | Rationale |
|---|---|---|
| D1 | Base = the seven shared manifests; overlays carry per-environment values | map shape; the standard base/overlay split |
| D2 | `namespace:` kustomization directive (base **and** overlay) replaces the six per-file `namespace:` fields; the **Namespace object's name** is set by the overlay strategic-merge patch | verified: the directive sets `metadata.namespace` on namespaced objects only and leaves the cluster-scoped Namespace untouched; render stays byte-semantic-identical to today (§5) |
| D3 | The Namespace object stays in the base (one of the seven) with its token name | parity: it is part of the current deployment; cluster-scoped objects are the one kind the directive cannot name |
| D4 | **No `configMapGenerator` / `secretGenerator`** — hand-written CM/Secret files | generators suffix the object name with a content hash (`autopen-…`), which breaks the deployment's `envFrom` refs and the runbook's named-Secret flow unless `disableNameSuffixHash: true` (a non-standard knob); "keep existing secret handling" (this task) = names frozen at `autopen` |
| D5 | **No `commonLabels`, no `namePrefix`/`nameSuffix`** | `commonLabels` mutates `spec.selector.matchLabels` → breaks running workloads and parity; all names (`autopen`, `autopen-tls`) are part of the parity/rollback contract (runbook §7 rolls out `deployment/autopen`) |
| D6 | ConfigMap keeps **all 10 keys** in the base (the 2 environment-specific values stay as tokens there) | the CM is the C2 app contract: the app fails fast on a missing key, so *every* render — including the bare base render — must be app-complete; environment values enter via the documented out-of-band substitution, not via an overlay split |
| D7 | Secret stays in the base **verbatim** (3 token values) — no overlay patch | secret values can never materialize in git (REQ-41); the base file *is* the existing documented placeholder handling; the out-of-band substitution flow covers it. Asymmetry with D8 is deliberate: non-secret env values can be real in git (overlay patch); secret values cannot (base token) |
| D8 | Ingress: the 3 tokens stay in the base (verbatim move); the overlay **JSON 6902** patch carries them | the 5-path Exact allowlist + TLS structure is the A-47/Gate-C contract — it must remain visible and intact in the base (a reviewer verifies it from one file); a host-less base would be a catch-all (the exact failure Gate C C12 punished); JSON 6902 is used instead of strategic merge because list-valued `rules`/`tls` fields risk silent duplication under merge, and v5.8.1 requires an explicit `target:` for JSON patches anyway (R2) |
| D9 | Deployment image = **`ghcr.io/gigawhat/autopen`** (canonical name, `:latest` in base) per the container-image handoff contract; overlay `images:` pins per environment; `imagePullPolicy: IfNotPresent` unchanged | the handoff note mandates exactly this name in deploy manifests. **Resolution rule if the merged `feat/container-image` tree differs:** the overlay's `images: name` must exactly match the merged base image reference (a mismatched entry no-ops silently — the parity diff in §5 catches it), with `newTag` = the merged base's tag as default. `imagePullSecrets`: **not** in the base (parity: the current pod spec has none, and a missing secret breaks kind applies); a private-registry pull secret is an overlay-level addition documented in `deploy/README.md` (t_70f9e104's file) |
| D10 | **No `components/` directory, no HPA** created by this phase | PDB has no per-environment delta (1 replica → `maxUnavailable: 1` is valid everywhere) → it stays a plain base resource; an HPA would violate the 1-replica in-memory rate-limiter contract (REQ-1/OOS-13) and is deliberately out of scope (the map row is conditional on the phase choosing component form — this phase chooses base form) |
| D11 | **No top-level `deploy/k8s/kustomization.yaml`** | the map row is conditional ("only if a top-level aggregator is added; the rendering entrypoint stays `deploy/k8s/overlays/<env>`") — decision: entrypoint stays the overlay |
| D12 | **Token substitution must re-quote values** (runbook flow, updated wording) | verified (R3): kustomize canonical output emits the tokens **unquoted**; substituting a value like `123456` or `false` unquoted changes the YAML type (number/bool into a string field) and breaks typed decode. The substitution step writes values with quotes |
| D13 | Only stable kustomize fields are used: `resources`, `namespace`, `patches` (+`target`), `images` | verified on kustomize v5.8.1 / kubectl v1.37.4 (§7); the layout has no version-pinned feature dependency — C14 pins the tool versions, the layout does not |

### 3.4 Files to move / delete (exact mapping)

Each move is a rename (map note: the seven flat rows stay because a rename shows as a
deletion under each old name). "Delta" = the only content change at move time.

| From | To | Delta at move |
|---|---|---|
| `deploy/k8s/namespace.yaml` | `deploy/k8s/base/namespace.yaml` | none (token name stays; cluster-scoped) |
| `deploy/k8s/configmap.yaml` | `deploy/k8s/base/configmap.yaml` | drop the `metadata.namespace` line (directive supplies it, D2); all 10 keys + comments verbatim (D6) |
| `deploy/k8s/secret.yaml` | `deploy/k8s/base/secret.yaml` | drop the `metadata.namespace` line; 3 `stringData` tokens + comments verbatim (D7) |
| `deploy/k8s/deployment.yaml` | `deploy/k8s/base/deployment.yaml` | drop the `metadata.namespace` line; `image:` → `ghcr.io/gigawhat/autopen:latest` (D9; refresh the stale "no image publishing" comment to point at the publish flow — comments are non-semantic); everything else verbatim |
| `deploy/k8s/service.yaml` | `deploy/k8s/base/service.yaml` | drop the `metadata.namespace` line; verbatim |
| `deploy/k8s/ingress.yaml` | `deploy/k8s/base/ingress.yaml` | drop the `metadata.namespace` line; the 3 tokens + 5-path allowlist + comments verbatim (D8) |
| `deploy/k8s/pdb.yaml` | `deploy/k8s/base/pdb.yaml` | drop the `metadata.namespace` line; verbatim |

After the move, `deploy/k8s/` contains exactly `base/` and `overlays/` — **no bare
duplicates remain** (the seven flat files are gone).

---

## 4. Parity contract

- **Anchor:** the pre-migration render of the seven flat files (post token
  substitution) is the baseline — captured in `test/k8s-baseline/*` by C14
  (`t_31a249e5`) before the migration commit.
- **Claim (verified — §7):** `kustomize build deploy/k8s/overlays/prod`, after
  substitution, is **semantically identical** to the current seven manifests: all 7
  objects, all names, namespaces, selectors, ports, the 5-path ingress allowlist, the
  10+3 config split, resources, probes, grace period.
- **Intentional differences (exactly these, all recorded in the PR body):**
  1. Deployment image: `__REGISTRY__/__IMAGE__` → `ghcr.io/gigawhat/autopen` (+
     overlay `images:` pin) — the container-image phase's contract (D9).
  2. Any **new** objects the merged container-image tree adds (e.g. a ServiceAccount
     for pull secrets) appear as *additions* in the parity diff — allowed, must be
     listed in the PR body; **modifications** of existing objects are not allowed.
  3. Comments: kustomize build emits canonical YAML without source comments —
     non-semantic (rationale comments live on in the source files).
- **Method:** the parity diff is C14's — `docs/k8s-validation.md` (t_31a249e5) defines
  the normalization. Two requirements this note imposes on it: compare **parsed**
  values, never raw text (R3 quoting), and treat the ingress path list as an invariant
  (any add/remove/reorder of the five paths is a **blocking** failure — A-47, Gate C
  C12).

---

## 5. Call sites to update (all of them)

| # | File | Current reference | Required change after migration | Owner (map / O-3b delegate) |
|---|---|---|---|---|
| 1 | `docs/runbook.md` §3 intro, §3.1 flow, §3.3 apply, §7 rollback | "7 plain-YAML manifests in `deploy/k8s/`"; substitute-in-scratch-then-apply; `kubectl apply --dry-run=client -f deploy/k8s/` + `kubectl apply -f deploy/k8s/`; "re-apply the prior manifest revision" | path wording → `deploy/k8s/base/` + `overlays/prod/`; flow becomes render (`kubectl kustomize deploy/k8s/overlays/prod`) → substitute on the **rendered** stream (quoted values, D12) → apply; rollback wording follows | C11; **delegate `t_e821ff9e`** — path/command references only. **Not permitted by the delegate:** the §3.2 ingress allowlist wording, the placeholder table content, the App permission matrix. See flags below |
| 2 | `README.md` quickstart step 2 | "substitute the tokens in `deploy/k8s/` … and `kubectl apply`" | add the kustomize render line to the deploy step | C11; **delegate `t_eb84c0e4`** (add new command lines) |
| 3 | `Makefile` | no k8s targets exist (verified: Go gate targets only) | **add** `render`/`validate`/`parity` targets invoking `scripts/*` (C14); never change existing gate targets | C0; **delegates `t_e821ff9e` then `t_eb84c0e4`** (add-only) |
| 4 | `.gitignore` | none | **add** `rendered/` and local tool-binary dirs if the C14 scripts bootstrap locally (CI workspace copies are transient) | C0; **delegate `t_eb84c0e4`** (add-only) |
| 5 | `.forgejo/workflows/ci.yml` | no k8s reference at all (verified) | add the manifest-validation job (render + offline schema + parity via `scripts/validate-k8s.sh`) — this satisfies the orchestrator's "workflow testing includes validating the k8s manifests"; **offline path only** (R1: the runner has no cluster) | C12; **`t_eb84c0e4`** (job text; `t_e821ff9e` must NOT touch CI files) |
| 6 | `deploy/README.md` | does not exist yet — **single writer this phase: `t_70f9e104`** (container-image branch) | deploy/rollback how-to documenting `deploy/k8s/overlays/prod` as the entrypoint, tag pinning, pull secret. The kustomize-deploy branch **does not touch this file**; if the merged version names an overlay this inventory does not prove exists (its card example says `overlays/staging`), that is collision rule 8/9 → planner, not a silent edit | C10 (t_70f9e104) |
| 7 | `docs/PLAN.md` | C10 component text, gate 11 (`-f deploy/k8s/`), the map rows themselves | none from this branch — planner-only (collision rule 10). Gate 11's command form is superseded by the C14 entrypoint (§7); the map rows for `base/`/`overlays/`/`components/` already exist (PR #3). Report, don't edit | planner (`t_bc6a20e0` re-runs O-4) |
| 8 | `docs/notes/architecture-and-contracts.md`, `docs/notes/verification-and-gates.md`, `docs/notes/mvp-scope-audit.md` (+ board notes) | reference the seven-file layout as the MVP state of record | **none** — O-2 planning artefacts, frozen; they document the MVP as it was. This note is the forward reference | frozen (no owner) |
| 9 | `AGENTS.md` | "deployed to k8s (1 replica)" | **none** — still true after the migration | frozen |
| 10 | `e2e/e2e_test.go` | no k8s reference (verified) | none | C13 (no change) |
| 11 | `docs/k8s-validation.md`, `scripts/*`, `test/k8s-baseline/*` | do not exist yet — sibling upstream on this branch | the validation spec consumes §4/§7/§8 of this note (especially R1 + the two §4 method requirements); C14 paths are already mapped (PR #3) | C14; **`t_31a249e5`** (spec + baselines), **`t_eb84c0e4`** (CI wiring) |

**Flags for the reviewer/planner (content this branch must NOT touch):**
- If the merged container-image tree puts the canonical `ghcr.io` name in the base
  deployment (expected — the handoff note mandates it), two runbook statements become
  stale: the §3.1 **registry/image row of the placeholder table** (the tokens no longer
  appear in any manifest) and the §3.3 **"no image publishing (OOS-22)"** sentence
  (the publish workflow lands on `feat/container-image`). Both are C11 *content*,
  outside the O-3b delegate → a planner/C11 item, reported here for the record.
- README quickstart step 2's existing wording is C11 content; the delegate may only
  **add**. If the old sentence survives alongside the new one, that residue is a
  planner item, not a delegate edit.

---

## 6. Commands (the set that must work once migration is done)

```sh
# 1. Render — the single entrypoint per environment (the overlay, never the base,
#    is the deployable unit; D11):
kubectl kustomize deploy/k8s/overlays/prod
kustomize build deploy/k8s/overlays/prod          # equivalent, standalone kustomize

# 2. Validate — no cluster required (C14 entrypoint; identical local and in CI;
#    docs/k8s-validation.md pins tools/versions/exit codes):
scripts/validate-k8s.sh deploy/k8s/overlays/prod
#   minimal manual form (all three verified — §7):
kubectl kustomize deploy/k8s/overlays/prod | kubeconform -strict -summary -

# 3. Apply — operator flow (runbook §3.3, updated):
kubectl kustomize deploy/k8s/overlays/prod > /tmp/autopen.rendered.yaml
#   substitute the documented tokens in the rendered stream (runbook §3.1 table;
#   envsubst or by hand — values that could parse as non-strings stay QUOTED, D12)
kubectl apply --dry-run=client -f /tmp/autopen.rendered.yaml   # needs a reachable API (R1)
kubectl apply -f /tmp/autopen.rendered.yaml
#   `kubectl apply -k deploy/k8s/overlays/prod` (no substitution) is NOT the operator
#   path while any token remains (secret values never materialize in git): it would
#   apply literal __TOKEN__ values. It is the post-real-values form only.

# 4. Rollback — unchanged (runbook §7):
kubectl rollout undo deployment/autopen -n <namespace>
```

---

## 7. Verification evidence (this audit, 2026-12-11)

Toolchain: `kubectl v1.37.4` (bundled kustomize **v5.8.1**) + host `kubeconform`, on
the exact seven files of `origin/main` @ `f285731`; the proposed tree was constructed
in scratch and rendered (no repo files touched).

| Check | Result |
|---|---|
| `kubectl kustomize` base render vs current seven files (parsed, canonical-JSON diff) | identical except the deployment image (intentional, D9) |
| `kubectl kustomize` overlay render, substituted, vs current seven files | **0 differing objects — full semantic parity** |
| Ingress allowlist in the render | exactly `/`, `/login/callback`, `/requests`, `/logout`, `/static/style.css`, all `pathType: Exact`; no `defaultBackend`; no ops-path rule (A-47 intact) |
| Namespace object in the render | `metadata.name` patched; **no** `metadata.namespace` (directive correctly skips cluster-scoped); all six namespaced objects carry the directive value |
| Deployment in the render | `replicas: 1`, selector `app:autopen`, probes, resources, grace period, `envFrom` refs preserved |
| ConfigMap / Secret in the render | 10 + 3 keys (C2 13-var contract intact) |
| `kubectl apply --dry-run=client` | **requires a reachable API server even with `--dry-run=client`** (GVK recognition hits the server; verified: fails on the dead `kind-qa-deploy-validate` context) → the no-cluster CI path is render + offline validator (R1) |
| `kubeconform -strict -summary` on the substituted overlay render | **7/7 valid, 0 invalid, 0 errors** |
| Quoting hazard (R3) | reproduced and mitigated: unquoted `123456`/`false` substitution flips YAML types; quoted substitution restores full parity |

---

## 8. Risks and non-goals

- **R1 — `kubectl apply` needs a live API (v1.37).** PLAN gate 11
  (`kubectl apply --dry-run=client`) implicitly required a reachable cluster; the CI
  self-hosted runner (git+curl image, no cluster) **cannot** run it. The CI validation
  job (`t_eb84c0e4`) must use the offline path: `kubectl kustomize` + pinned
  `kubeconform` (C14 spec owns the version pin + digest, mirroring the existing
  sha256-verified bootstrap pattern in `ci.yml`).
- **R2 — JSON 6902 patches require an explicit `target:`** (verified on kustomize v5.8.1:
  "must specify a target for JSON patch"). Encoded in §3.2. Strategic-merge patches
  self-identify via their own `kind`/`name`; the `target:` is harmless-but-required for
  JSON.
- **R3 — substitution quoting (verified, §7).** Kustomize emits tokens unquoted; the
  substitution step must re-quote values (D12). The parity diff must compare parsed
  values, not text (§4).
- **R4 — strategic-merge list hazards on the Ingress** (`rules`/`tls` lists) — avoided
  by the JSON 6902 choice (D8); the five-path allowlist is a **blocking** parity
  invariant either way (§4).
- **R5 — selectors and names are frozen.** No `commonLabels`/`namePrefix`/`nameSuffix`
  (D5); a label/selector mutation can evict a running workload.
- **R6 — 1-replica contract.** No HPA, no replicas override, PDB `maxUnavailable: 1`
  frozen (A-28, REQ-1/OOS-13) — an "obvious" scaling change is out of this phase's
  authority.
- **R7 — secret material never in git (REQ-41).** The apply flow always includes the
  out-of-band substitution step; `kubectl apply -k` is a validation-only path in this
  phase.
- **R8 — rebase ordering (collision rule 8).** `feat/kustomize-deploy` branches from
  `main` and must rebase onto the merged `feat/container-image` tree **before its first
  `deploy/` commit**. This commit is docs-only (no rebase hazard now); the migration
  commit (`t_e821ff9e`) rebases first. The merged tree settles exactly three open
  questions, each with a resolution rule here: image representation (D9), `components/`
  existence (D10), `deploy/README.md` overlay naming (call-site 6). A rebase conflict in
  a path this card does not own = stop, `hotspot:` comment, escalate.
- **R9 — no Helm (OOS-21):** `deploy/charts/**`, `deploy/helm/**`, `Chart.yaml` are
  absent paths — their appearance on a phase branch is a defect to escalate.
- **R10 — version drift:** the layout uses only stable fields (D13, §7); C14 pins the
  toolchain so local and CI render identically.
- **Non-goals:** no CD/GitOps (ArgoCD/Flux — OOS-22 territory), no alerting or
  ServiceMonitor/PodMonitor (OOS-21/OOS-4), no HSTS, no multi-replica, no second
  environment (§2).

---

## 9. Handoff pointers

- `docs/PLAN.md` §File Ownership Map — the pinned shape (map wins over this note);
  O-3b delegates; collision rules 8–10. **Planner-owned; this card does not edit it.**
- `docs/k8s-validation.md` (t_31a249e5, this branch) — validation spec consuming §4/§7.
- `deploy/README.md` (t_70f9e104, `feat/container-image`) — operator how-to, single
  writer; entrypoint = `deploy/k8s/overlays/prod`.
- `docs/notes/container-image.md` (t_2b9c6d22, `feat/container-image`) — canonical
  image reference `ghcr.io/gigawhat/autopen`, tag contract `sha-<shortsha>`/`latest`.
- `docker/BASE_IMAGES.md` (t_2b9c6d22) — base-image digest pins.
- `docs/runbook.md` §1/§3/§7 — App-per-environment, placeholder table, apply/rollback.

---

## 10. Deviations (t_e821ff9e — appended per the header's authority, 2026-12-11)

§8 R8 required the migration card to take in the `feat/container-image` tree
**before** its first `deploy/` commit. The tree landed via merge `98fd3d5`
(tip `ce3f14f` — **not yet merged to `main`**). The landed tree is **not** the
§3 target; the differences, all verified on this branch:

| # | §3 target (this note) | Landed tree (t_70f9e104, C10) |
|---|---|---|
| 1 | base = the seven manifests verbatim (token-faithful; the `namespace:` directive carries `__NAMESPACE__`) | base = **5** files with all-**concrete** values (`namespace: autopen`) plus a **ServiceAccount**; the **Secret is absent from the whole tree** (D7 keeps it in the base; the task says keep existing Secret handling) |
| 2 | exactly one overlay — `prod` (§2 ruling: one environment exists) | **two** overlays (`prod`, `staging`); `deploy/README.md` asserts "the environments present here (`staging`, `prod`) are the ones that exist today" — contradicts §2 directly |
| 3 | environment values are `__TOKEN__`s, substituted out-of-band (D6/D7/D12; runbook §3.1 flow) | **concrete defaults + sentinels**: `autopen-prod`, `autopen.example.com`, `letsencrypt-prod`, `ingress-nginx`, `REPLACE_WITH_*` (config), `sha-0000000` (image) — the rendered stream matches neither the runbook token table nor the C14 `__PLACEHOLDER__` convention |
| 4 | no `components/` (D10); PDB + Ingress are plain base resources | `components/{pdb,ingress,hpa}`; both overlays opt into pdb+ingress; the HPA is enabled nowhere (pinned 1/1 no-op — OOS-13 respected) |
| 5 | the image delta is the **only** allowed difference (§4); **modifications of existing objects are not allowed** | the Deployment gains labels, a RollingUpdate strategy, `serviceAccountName`, liveness/readiness timing params, a startupProbe, and `imagePullSecrets[ghcr-pull]`; **every rendered object** gains `app: autopen` labels and a concrete namespace |

**Verification evidence** (this branch; kubectl v1.37.4 with bundled kustomize
v5.8.1; kubeconform `-strict -kubernetes-version 1.37.0`):

| Check | Result |
|---|---|
| `kubectl kustomize` — base / overlays/prod / overlays/staging | render OK: 5 / 7 / 7 objects; **kubeconform 100% valid** |
| `kubectl apply --dry-run=client -k` (live kind cluster v1.37.0 — recreated `kind-qa-deploy-validate`; the prior node container had been pruned) | base, prod, and staging all pass (satisfies R1's live-API requirement locally) |
| `scripts/validate-k8s.sh` (C14 entrypoint; base + every overlay + components) | **exit 1** — `no-latest-image` **blocking** on base and staging (both render `ghcr.io/gigawhat/autopen:latest`); prod (`sha-0000000` sentinel) and the 3 components pass |
| `scripts/parity-diff.sh test/k8s-baseline/base.yaml deploy/k8s/overlays/prod` | **exit 1** (214-line canonical diff): of the 7 baseline objects, **all 6 shared objects differ** (namespace value, image, labels, added fields, sentinel values); the **Secret is dropped**; a **ServiceAccount is added**; zero objects are semantically identical. The 5-path ingress allowlist (A-47), selectors, ports, resources, probe paths, and grace period are intact |
| O-4 map check (pinned-script form, `BASE=6a47aeb BRANCH=<this tip>`) | **MAP COMPLETE** — 35 added paths, 0 unmapped |

**Consequence.** The acceptance criteria "rendered output is semantically equivalent to
the old raw manifests" and "no bare duplicate manifests remain" **cannot be satisfied**
against the landed tree, and deleting the seven flat manifests would delete the **only
copy of the Secret definition** and the parity anchor. The deletion is therefore
**held**; the seven flat files remain on the branch next to the kustomize tree until
the conflict below is resolved.

**Resolution options (planner ruling required — collision rule 8/9; §3 header):**

- **A — conform the still-unmerged `feat/container-image` tree to this note.** Token-
  faithful base (the seven files, `__TOKEN__`s, Secret in base), one overlay, no
  probe/strategy/label additions — while keeping the tree's non-conflicting contracts
  (canonical image name, ServiceAccount, pull-secret documentation, the optional HPA
  no-op). Parity then passes by construction; the migration card deletes the flat
  files and re-verifies.
- **B — accept the landed tree** and re-rule the frozen items: §2 (does staging
  exist?), §4 (parity anchor = the concretized values; Secret out-of-band by design),
  D6/D7/D12 (sentinels replace the token flow), and the C14 `no-latest-image` rule
  (base/staging tracking `:latest` becomes a deliberate design, not a finding). B
  re-litigates frozen artefacts owned by three cards.

**Recommendation: A** — every frozen contract stays intact and only the still-unmerged
branch is amended; B re-opens §2/§4 and the C14 gate. Independent of the ruling,
two C11/planner items from §5 are now live on this branch: the runbook §3.1
registry/image table row and the §3.3 OOS-22 sentence go stale with the canonical
image + publish workflow, and `deploy/README.md`'s staging claim needs the planner's
scope ruling.

**Resolution (planner ruling `t_a806808d`, 2026-12-11): Option A′** — conform the C10
tree, with one planner amendment at the image representation (B rejected). The literal
§3/D9 tree fails both frozen gates (C14 `no-latest-image` blocking; parity against the
token-faithful baseline at the image line), so the base image stays the **untagged**
`__REGISTRY__/__IMAGE__` token (D9′) and the canonical name + `newTag: __IMAGETAG__`
enter in the overlay `images:` transformer. The conform landed on `feat/container-image`
(`t_3aa29a0f`, `dfbc7b4`, tip `005ec56`) and was merged into this branch; all five
divergences above are resolved by it. This card then completed the migration: deleted
the seven flat `deploy/k8s/*.yaml` (§3.4) in the same commit as this line, and applied
the ruling's one-off C11 grant to `docs/runbook.md` (the §3.1 registry/image table row,
the §3.3 OOS-22 sentence, and the O-3b path/command references the deletion makes
stale). The `deploy/README.md` "kept flat files" wording (its §7 + tree diagram) is C10
content this branch must not edit — flagged for a follow-up.
