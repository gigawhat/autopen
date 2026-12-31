# syntax=docker/dockerfile:1
# autopen — production container image (PLAN.md C10, A-29).
#
# Canonical image reference: ghcr.io/gigawhat/autopen — the name used by the
# publish workflow and the deployment manifests.
# Tag contract: sha-<shortsha> (immutable) plus latest on main. See
# docs/notes/container-image.md for the full handoff (port, entrypoint,
# probes, build args, base-image pins).
#
# Base images are pinned by TAG AND DIGEST for reproducible builds. The
# digests are the multi-arch manifest-list digests captured 2026-12-11 (the
# golang index resolves to Go 1.27.5, matching the CI bootstrap in
# .github/workflows/ci.yml). Re-pin procedure: docker/BASE_IMAGES.md.
#
# Build args (all optional — CI passes them on publish):
#   VERSION     -> org.opencontainers.image.version   (default 0.1.0)
#   GIT_SHA     -> org.opencontainers.image.revision  (default unknown)
#   BUILD_DATE  -> org.opencontainers.image.created, RFC 3339 UTC (default unknown)
#
# Runtime: static Go binary (CGO_ENABLED=0) on distroless-static,
# UID/GID 65532:65532 (the distroless nonroot user; matches the runAsUser in
# deploy/k8s/base/deployment.yaml). Listens on :8080 (config ADDR default), logs
# JSON to stdout. Health probes: GET /healthz (liveness) and GET /readyz
# (readiness) on 8080 — reachable in-cluster only, no ingress rule (A-47).
# distroless ships no shell, so there is deliberately no Docker HEALTHCHECK:
# the k8s httpGet probes are the health mechanism (REQ-44).
#
# The app is stateless and writes no files, so the runtime stage needs no
# writable paths — it works under readOnlyRootFilesystem (A-27).

ARG VERSION=0.1.0
ARG GIT_SHA=unknown
ARG BUILD_DATE=unknown

FROM golang:1.27@sha256:69a66737734b5ce5a8fd0d5f4a6f2cfa052d4c5771d9617947b0603680551deb AS deps
WORKDIR /src
# Lockfile first, source second: the dependency layer caches across
# source-only changes. go.sum pins every module hash — deterministic install,
# no floating upgrades.
COPY go.mod go.sum ./
RUN go mod download

FROM deps AS build
COPY . .
# CGO off: the distroless static base has no libc, a cgo binary would not
# run (A-29). -trimpath drops source paths; -s -w strips symbols.
RUN --mount=type=cache,target=/go/pkg/mod,from=deps,source=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/autopen ./cmd/autopen

FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab

ARG VERSION
ARG GIT_SHA
ARG BUILD_DATE
LABEL org.opencontainers.image.title="autopen" \
      org.opencontainers.image.description="Break-glass GitHub PR approval service — single stateless Go binary" \
      org.opencontainers.image.source="https://github.com/gigawhat/autopen" \
      org.opencontainers.image.revision="$GIT_SHA" \
      org.opencontainers.image.version="$VERSION" \
      org.opencontainers.image.created="$BUILD_DATE" \
      org.opencontainers.image.licenses="Apache-2.0"

# 65532:65532 = the distroless nonroot user; numeric form so no /etc/passwd
# lookup is needed and the k8s runAsUser match is explicit.
USER 65532:65532
# Single artifact in the runtime stage — nothing else from the builder.
COPY --from=build --chown=65532:65532 /out/autopen /autopen
WORKDIR /
EXPOSE 8080
ENTRYPOINT ["/autopen"]
