# Container Image — Build & Handoff Contract

- **Kanban:** t_2b9c6d22 (C10 image surface on `feat/container-image`)
- **Date:** 2026-12-11
- **Scope:** `Dockerfile`, `.dockerignore`, `docker/BASE_IMAGES.md`. Sibling
  cards on the same branch: publish workflow → C12 (t_38eed5e3),
  deploy/kustomize → C10 (t_70f9e104), security review → t_b0bf6f35, final
  gate + single PR → t_e4c740aa.

## Image reference — single source of truth

- **`forgejo.tailf3731.ts.net/gigawhat/autopen`** — lowercased org/repo under
  this instance's container registry (the registry that hosts the repo; the
  original GHCR target was never actually published — the first post-merge main
  run of 2026-12-12 failed at the GHCR login and no image landed there).
  Every consumer (publish workflow, deploy manifests, docs) must use exactly
  this name.
- **Tags:** `sha-<shortsha>` (immutable, every merge to main) plus `latest`
  (default branch only). The tag contract belongs to the publish workflow;
  this document and the Dockerfile header record it so the three stay aligned.

## Runtime contract

- **Port:** `8080/tcp` — the single listener (`ADDR` default `:8080`; the
  service also serves the UI, `/metrics`, and the probes on it).
- **Entrypoint:** exec form `["/autopen"]`. The static Go binary *is* the
  entrypoint — no wrapper script, because the runtime stage (distroless)
  ships no shell.
- **User:** `65532:65532` — the distroless nonroot user; matches `runAsUser`/
  `runAsGroup` in `deploy/k8s/deployment.yaml`.
- **Health:** `GET /healthz` (liveness) and `GET /readyz` (readiness) on 8080
  — reachable **in-cluster only**, no ingress rule, 404 at the edge (A-47).
  There is deliberately **no Docker HEALTHCHECK**: distroless has no shell
  and the k8s `httpGet` probes are the health mechanism (REQ-44).
- **Read-only root fs:** the app is stateless and writes no files (audit
  events go to stdout), so the image needs no writable paths — it runs under
  `readOnlyRootFilesystem: true` (A-27). No `VOLUME`/`WORKDIR` write surface.
- **Config:** the 13-var env contract lives in exactly one place —
  `internal/config/config.go` (C2, A-36) — and is deliberately **not**
  restated here (a second copy is how the plan drifts). What the smoke test
  needs: the 5 `required: true` rows of that file (`GITHUB_APP_ID`,
  `GITHUB_APP_PRIVATE_KEY`, `GITHUB_CLIENT_ID`, `GITHUB_CLIENT_SECRET`,
  `SESSION_KEY`) in valid shape; the 8 others have defaults. The probes
  answer without contacting GitHub, so dummies of valid shape suffice.

## Build

- **Local:** `docker build -t local/app:dev .`
  **CI:** same, plus `--build-arg VERSION=<semver> --build-arg GIT_SHA=<sha> --build-arg BUILD_DATE=<rfc3339-utc>`.
- **Build args → OCI labels:** `VERSION` (default `0.1.0`) →
  `org.opencontainers.image.version`; `GIT_SHA` (default `unknown`) →
  `org.opencontainers.image.revision`; `BUILD_DATE` (default `unknown`) →
  `org.opencontainers.image.created`; fixed labels: `title`, `description`,
  `source` (the repo URL), `licenses` (Apache-2.0).
- **Base images:** pinned by tag **and** digest in `Dockerfile`; the pin of
  record and the re-pin procedure are in `docker/BASE_IMAGES.md`.
- **Dependency install:** `go mod download` from `go.sum` (lockfile — no
  floating upgrades). Layer order: `go.mod`/`go.sum` → download → source →
  build, so source-only changes keep the dependency layer cached.
- **Context:** `.dockerignore` keeps it to 16.65 kB — no `.git`, no tests,
  no docs, no CI config, no env files/keys can enter a layer.

## Verified (2026-12-11, docker 29.5.2 on colima, linux/arm64)

| Check | Result |
|-------|--------|
| `docker build -t local/app:dev .` | exit 0; context 16.65 kB |
| Source-only rebuild | dependency + download layers CACHED |
| `docker run` with the 5 required vars | starts; log `{"msg":"listening","addr":":8080"}` |
| `GET /healthz` / `GET /readyz` | 200 `ok` / 200 `ready` |
| Non-root runtime | `docker top` → `/autopen` as **UID 65532** (distroless has no `id`; `docker top` is the equivalent proof) |
| Final image size | **23.8 MB** uncompressed / **5.3 MB** compressed (arm64; the amd64 CI build differs slightly) |
| Binary `/autopen` | 12.78 MB (stripped, `-trimpath`), mode 0755, uid/gid 65532 |
| Rootfs audit (1444 entries) | no `.git`, no Go toolchain, no source tree, no test code, no `.env`/keys — distroless base + the single binary |

## Deliberate omissions

- **`.hadolint.yaml`** — not added: this host's CI gate (`.forgejo/workflows/ci.yml`)
  runs Go commands only, so a linter config with no runner is dead weight.
  The map row exists (C10); add the file when a hadolint step lands.
- **`HEALTHCHECK`** — see Runtime contract (no shell in distroless).
- **Registry push** — out of scope for this card (the MVP's OOS-22 held);
  publishing is the C12 workflow on the same branch.
