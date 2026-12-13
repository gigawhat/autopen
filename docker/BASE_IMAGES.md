# Base Images — pin of record for the autopen container image

- **Kanban:** t_2b9c6d22 (C10 image surface on `feat/container-image`)
- **Date:** 2026-12-11
- **Why a file:** the Dockerfile pins its bases by tag **and** digest. This
  note is the pin of record — it says what the digests resolve to, when they
  were captured, and exactly how to re-pin — so a future base bump is a
  reviewed, reproducible change instead of a guess.

## Current pins

| Base | Tag | Digest (multi-arch manifest list) | Resolves to |
|------|-----|-----------------------------------|-------------|
| Builder | `golang:1.27` | `sha256:69a66737734b5ce5a8fd0d5f4a6f2cfa052d4c5771d9617947b0603680551deb` | Go 1.27.5 (the `1.27` and `1.27.5` tags resolve to the same index as of the capture date); platforms include amd64/linux and arm64/linux |
| Runtime | `gcr.io/distroless/static-debian12:nonroot` | `sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab` | static Go runtime, `nonroot` user = 65532:65532; platforms amd64/arm64/arm/ppc64le/s390x linux |

Both are the images PLAN.md A-29 pins for C10. The builder's Go version
matches the CI bootstrap in `.forgejo/workflows/ci.yml` (go1.27.5,
sha256-verified from go.dev), so gate builds and image builds use the same
toolchain.

## How to verify a pin

```sh
# What a tag currently resolves to (registry manifest-list digest):
docker manifest inspect golang:1.27 | head        # or the registry token API
docker pull golang:1.27
docker inspect --format '{{.Config.User}}' golang:1.27   # sanity

# Inside the builder:
docker run --rm golang:1.27@sha256:<digest> go version
```

## How to re-pin (base bump)

1. Decide the new tag (e.g. `golang:1.28`, `distroless/static-debian13:nonroot`).
2. Capture the **manifest-list** digest — the digest of the multi-arch index,
   not a platform-specific manifest. Without a CLI helper, the anonymous
   registry API works:

   ```sh
   # Docker Hub
   TOKEN=$(curl -fsSL 'https://auth.docker.io/token?service=registry.docker.io&scope=repository:library/golang:pull' \
     | python3 -c 'import json,sys; print(json.load(sys.stdin)["token"])')
   curl -sI -H "Authorization: Bearer $TOKEN" \
     -H 'Accept: application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.list.v2+json' \
     https://registry-1.docker.io/v2/library/golang/manifests/<tag> | grep -i docker-content-digest

   # gcr.io
   TOKEN=$(curl -fsSL 'https://gcr.io/v2/token?scope=repository:distroless/static-debian13:pull' \
     | python3 -c 'import json,sys; print(json.load(sys.stdin)["token"])')
   curl -sI -H "Authorization: Bearer $TOKEN" \
     -H 'Accept: application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.list.v2+json' \
     https://gcr.io/v2/distroless/static-debian13/manifests/<tag> | grep -i docker-content-digest
   ```

   (`crane digest <image>:<tag>` returns the same value where available.)
3. Update the `FROM ...@sha256:` line in `Dockerfile` **and** this table in
   the same commit.
4. Re-run the image gate (`docker build -t local/app:dev .`) and the smoke
   run (see `docs/notes/container-image.md`); confirm the runtime base still
   has the `nonroot` user = 65532 (or update the `USER` line to match) and
   that `/healthz` + `/readyz` respond.

## Constraints on base choice

- **Runtime must stay distroless-static (or equivalent no-shell):** the app
  needs no libc (CGO off), no shell, and no writable paths
  (`readOnlyRootFilesystem: true` in `deploy/k8s/base/deployment.yaml`).
- **`nonroot` must remain 65532:65532**, or the `USER` line and the k8s
  `runAsUser`/`runAsGroup` values change together in the same review.
- No `latest`-tag bases: every `FROM` needs a concrete tag **and** a digest.
