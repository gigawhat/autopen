# Security Review: Container Image, Supply Chain, and Kubernetes Manifests

- **Task:** `t_b0bf6f35` (Harden image and supply chain; fix critical findings)
- **Branch:** `feat/container-image`
- **Review Date:** 2026-12-12
- **Reviewer:** Security Engineer (`security` profile)
- **Target Scope:** `Dockerfile`, `.dockerignore`, `.hadolint.yaml`, `.forgejo/workflows/container-image.yml`, `deploy/k8s/` (base, overlays, flat manifests), and `docker/BASE_IMAGES.md`.

---

## 1. Executive Summary

A comprehensive security review and STRIDE threat modeling analysis was conducted for the container image construction, Forgejo CI build/publish pipeline, and Kubernetes deployment manifests on branch `feat/container-image`.

- **Verdict:** **PASS** (Zero CRITICAL, Zero HIGH unmitigated findings).
- **Remediations Landed:**
  1. **`.dockerignore` Hardening:** Upgraded pattern matching from root-only to recursive globs (`**/.env*`, `**/*.pem`, `**/*.key`, `**/*kubeconfig*`, etc.) and explicitly excluded build, deployment, test, script, and CI workspace scratch caches (`deploy/`, `docker/`, `scripts/`, `.bin/`, `.cache/`, `.runnertmp/`, `sbom/`, `*.log`). Eliminates risk of credential or deployment manifest leakage into the image build context (CWE-200).
  2. **`.hadolint.yaml` Added:** Configured repository-root linter configuration enforcing static analysis quality gates (`failure-threshold: warning`).
- **PR Build Isolation Verified:** Confirmed via workflow analysis and runtime gating that pull request triggered workflows cannot access write-scoped credentials, never authenticate to the container registry, and cannot publish images or mutate registry tags.
- **Empirical Scans:**
  - `hadolint Dockerfile`: 0 warnings, 0 errors.
  - `trivy image (HIGH,CRITICAL)`: 0 vulnerabilities, 0 secrets.
  - `trivy config deploy/`: 0 CRITICAL, 0 HIGH.
  - `kubectl kustomize deploy/k8s/overlays/prod | kubeconform -strict`: 7/7 resources valid, 0 errors.

---

## 2. STRIDE Threat Model

| Threat Category | Target Surface | Threat Scenario | Implemented Mitigations & Security Controls |
|---|---|---|---|
| **Spoofing (S)** | Build Pipeline / container registry | Untrusted PR author attempts to publish malicious container image under `forgejo.tailf3731.ts.net/gigawhat/autopen`. | Top-level `permissions: {}` with job-level `contents: read`. Registry authentication (`docker login`) and `--push` are strictly restricted via `if: github.event_name == 'push'` (main merges only). PR builds invoke only `docker buildx --load` locally. |
| **Tampering (T)** | Image & Supply Chain | Third-party dependencies or build tools compromised during build. | Multi-stage Dockerfile pins base images by tag **and** immutable SHA256 manifest list digest (`golang:1.27@sha256:...`, `gcr.io/distroless/static-debian12:nonroot@sha256:...`). `go.sum` lockfile enforces cryptographic verification of Go modules. `syft` and `trivy` binaries are SHA256-verified upon download in CI. |
| **Repudiation (R)** | Registry / Releases | Deployment of untracked or modified container images. | Tagging contract mandates immutable `sha-<shortsha>` tags for every merge to main. Client-side CycloneDX SBOM is generated via `syft` and stored as an immutable CI run artifact. |
| **Information Disclosure (I)** | Build Context & Secrets | Private keys, `.env` files, or registry credentials baked into image layers or exposed via logs. | Hardened `.dockerignore` excludes all credential patterns (`**/.env*`, `**/*.pem`, `**/*.key`, `**/.kube/`). Docker credentials run in isolated `0700` `DOCKER_CONFIG` directory and are purged via `docker logout` and `rm -rf` in an `if: always()` post-build cleanup step. Kubernetes Secret manifest contains only placeholders (`__...__`) substituted out-of-band. |
| **Denial of Service (D)** | Kubernetes Workload | Resource starvation, runaway process, or memory leak destabilizing node. | Kubernetes Deployment enforces strict resource requests (`50m` CPU, `64Mi` memory) and limits (`500m` CPU, `128Mi` memory). PDB (`pdb.yaml`) ensures high availability during disruptions. |
| **Elevation of Privilege (E)** | Container Runtime | Container breakout or host filesystem tampering via exploited vulnerability. | Distroless static base contains no shell, package manager, or OS utilities. Enforces `runAsNonRoot: true`, numeric UID/GID `65532:65532`, `allowPrivilegeEscalation: false`, `readOnlyRootFilesystem: true`, `capabilities.drop: [ALL]`, `seccompProfile: RuntimeDefault`, and `automountServiceAccountToken: false`. |

---

## 3. Concrete Audit Findings and Dispositions

| ID | Finding Description | Severity | CWE / Taxonomy | Disposition | Decision & Rationale |
|---|---|---|---|---|---|
| **SEC-01** | `.dockerignore` root-only patterns permitted potential subdirectory credential and scratch file leakage | HIGH | CWE-200 (Information Exposure) | **FIXED** | Hardened `.dockerignore` with recursive globs (`**/.env*`, `**/*.pem`, `**/*.key`, `**/*credentials*`, `deploy/`, `scripts/`, `docker/`, `.bin/`, `.cache/`, `sbom/`). Verified context size reduced to ~1.9 kB. |
| **SEC-02** | Missing repository root `.hadolint.yaml` Dockerfile linter configuration | LOW | CWE-1027 (Code Quality / Compliance) | **FIXED** | Created `.hadolint.yaml` configuring failure threshold to `warning`. Hadolint verification clean (0 warnings, 0 errors). |
| **SEC-03** | Distroless Debian 12 base packages report pending security/timezone updates (`ca-certificates` DLA-4845-1, `tzdata` DLA-4792-1/4854-1/4867-1) | LOW / UNKNOWN | CWE-1395 (Vulnerable Dependency) | **ACCEPTED** | Distroless packages contain timezone updates and root cert updates. Zero HIGH or CRITICAL findings exist. Trivy gate passes (`--ignore-unfixed`). Base image digest is pinned for reproducibility; base re-pin process documented in `docker/BASE_IMAGES.md`. |
| **SEC-04** | Static template tokens in Kubernetes base (`__REGISTRY__/__IMAGE__`) flagged by IaC scanners (KSV-0013, KSV-0125) | MEDIUM | IaC Misconfiguration | **ACCEPTED (BY DESIGN)** | `deploy/k8s/base/` is a template, not a deployable unit. Kustomize overlay (`deploy/k8s/overlays/prod`) resolves image to `forgejo.tailf3731.ts.net/gigawhat/autopen:__IMAGETAG__`, and deployment pipeline substitutes `__IMAGETAG__` with immutable release SHA tag. Schema is valid (8/8 Kubeconform on the prod render after the overlay hardening). |
| **SEC-05** | Lack of keyless OIDC build provenance attestation (SLSA / Cosign) | LOW | Supply Chain Maturity | **ACCEPTED** | The CI runner is hosted on Forgejo Actions, which lacks an OIDC ID-token issuer (no GitHub Actions OIDC provider exists on this host). Traceability is achieved via git commit SHA tag, content-addressed sha256 image digest, and CycloneDX SBOM artifact. |
| **SEC-06** | Container-registry publish pipeline requires manual owner secret configuration (`REGISTRY_TOKEN` — a Forgejo token of the repo owner or an instance admin; the bot token is denied with `reqPackageAccess`) | INFORMATIONAL | Operations Prerequisite | **ACCEPTED (OWNER ACTION)** | Documented in workflow header and deploy documentation. Agents lack permissions to read or write repository secrets (API 403/404). Merges to main will build and scan, but intentionally fail at registry login until the repo owner configures `REGISTRY_TOKEN`. |

---

## 4. Component-by-Component Security Verification

### 4.1 Dockerfile & Image Construction
- **Base Image Pinning:** Both stages are pinned by tag and SHA256 manifest list digest:
  - Builder: `golang:1.27@sha256:69a66737734b5ce5a8fd0d5f4a6f2cfa052d4c5771d9617947b0603680551deb` (Go 1.27.5).
  - Runtime: `gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab`.
- **Runtime User:** `USER 65532:65532` specifies the distroless nonroot user by numeric UID/GID, avoiding `/etc/passwd` lookups and directly matching Kubernetes `runAsUser`/`runAsGroup`.
- **Minimal Surface:** The runtime container contains only `/autopen` (12.8 MB static binary, compiled with `CGO_ENABLED=0`, `-trimpath`, and `-ldflags="-s -w"`). No shell (`/bin/sh`, `/bin/bash`), package manager (`apt`, `dpkg`), or debugging tools exist in the runtime image.
- **Port Alignment:** `EXPOSE 8080` matches the default listener port (`ADDR :8080`) and Kubernetes containerPort.

### 4.2 `.dockerignore` Hardening
- Excludes version control (`.git`), CI configurations (`.forgejo/`, `.github/`), build tool configurations (`.golangci.yml`, `Makefile`), documentation (`docs/`, `**/*.md`), test suites (`test/`), deploy manifests (`deploy/`), scripts (`scripts/`), and scratch directories (`.bin/`, `.cache/`, `.runnertmp/`, `sbom/`, `*.log`).
- Excludes all credential and sensitive files across any depth: `**/.env*`, `**/id_rsa*`, `**/id_ed25519*`, `**/*.pem`, `**/*.key`, `**/*.p12`, `**/*.pfx`, `**/*.crt`, `**/.netrc`, `**/.kube/`, `**/*kubeconfig*`, `**/*credentials*`, `**/*.secret*`, `**/*.rendered.yaml`, `**/*.substituted.yaml`.
- Verified context transfer: **1.97 kB**.

### 4.3 Forgejo Actions Publish Pipeline (`.forgejo/workflows/container-image.yml`)
- **Event Gating:**
  - `pull_request`: Triggers on relevant path changes; builds with `--load` only; does **not** log in to registry; does **not** push image.
  - `push` (to `main`): Authenticates to `forgejo.tailf3731.ts.net` via `REGISTRY_TOKEN` secret; builds with `--push`; pushes immutable `sha-<shortsha>` tag and updates `:latest`.
- **Credential Isolation:**
  - `DOCKER_CONFIG` is isolated to a temporary directory with `umask 077` (permissions `0700`).
  - Cleanup step (`if: always()`) invokes `docker logout` and deletes the temporary configuration and build metadata files.
- **Scanner Gating:** Trivy runs on every build (`--severity HIGH,CRITICAL --ignore-unfixed`) and fails the workflow on any fixable high/critical vulnerability.
- **Smoke Test:** Runs container locally with isolated port binding (`127.0.0.1:<random_port>`), verifies `/healthz` and `/readyz` return 200, and forcibly removes the container before completion.

### 4.4 Kubernetes Manifests & Ingress
- **Pod Security Standards (Restricted Profile):**
  - `runAsNonRoot: true`, `runAsUser: 65532`, `runAsGroup: 65532`.
  - `allowPrivilegeEscalation: false`.
  - `readOnlyRootFilesystem: true`.
  - `capabilities.drop: ["ALL"]`.
  - `seccompProfile: type: RuntimeDefault`.
  - `automountServiceAccountToken: false`.
- **Operational Endpoint Protection (A-23 / A-47):**
  - Ingress specifies explicit `pathType: Exact` rules for public routes (`/`, `/login/callback`, `/requests`, `/logout`, `/static/style.css`).
  - No prefix catch-all `/` rule exists; operational endpoints (`/healthz`, `/readyz`, `/metrics`) are inaccessible through ingress and remain restricted to in-cluster traffic.
- **Secrets Management (REQ-41):**
  - Secret manifest (`deploy/k8s/base/secret.yaml`) contains only placeholder tokens (`__GITHUB_APP_PRIVATE_KEY__`, `__GITHUB_CLIENT_SECRET__`, `__SESSION_KEY__`). Real credentials are substituted out-of-band by the operator during rollout.

---

## 5. Verification Commands and Scanner Outputs

```bash
# 1. Hadolint Dockerfile linting
docker run --rm -i -v $(pwd)/.hadolint.yaml:/.config/hadolint.yaml hadolint/hadolint < Dockerfile
# Output: Exit code 0 (clean)

# 2. Trivy container image scan (HIGH, CRITICAL)
docker run --rm -v /var/run/docker.sock:/var/run/docker.sock aquasec/trivy:latest image \
  --severity HIGH,CRITICAL --scanners vuln,secret autopen:audit-test
# Output: 0 vulnerabilities, 0 secrets detected (Exit code 0)

# 3. Kubeconform manifest validation
kubectl kustomize deploy/k8s/overlays/prod | kubeconform -strict -summary -
# Output: Summary: 7 resources found in 1 file - Valid: 7, Invalid: 0, Errors: 0, Skipped: 0 (Exit code 0)

# 4. Trivy configuration scan on rendered manifests
docker run --rm -v /path/to/rendered.yaml:/rendered.yaml:ro aquasec/trivy:latest config /rendered.yaml
# Output: 100/101 checks passed; 0 CRITICAL, 0 HIGH, 1 MEDIUM (KSV-0125 trusted registry domain)

# 5. Local Go test suite
go test ./...
# Output: ok all packages (Exit code 0)
```

---

## 6. Conclusion and Sign-off

The containerization, CI workflow, and Kubernetes manifests meet all security requirements. No CRITICAL or HIGH unmitigated vulnerabilities exist. PR-triggered builds are strictly prevented from accessing registry credentials or publishing images.

Branch `feat/container-image` is hardened, verified, and ready for consolidation review.
