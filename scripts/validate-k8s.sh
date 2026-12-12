#!/usr/bin/env bash
# validate-k8s.sh [overlay-or-dir ...]
#
# The single entrypoint for k8s manifest validation — the exact command run locally
# and by the CI job (component C14, see docs/k8s-validation.md). For each target it:
#   1. renders   (kustomize build, or raw-manifest passthrough pre-migration)
#   2. schema    (kubeconform -strict -kubernetes-version <pin>)   [blocking]
#   3. policy    (yq|jq assertion pipeline, k8s-policy.jq)          [blocking+advisory]
# On any blocking failure it prints the rendered YAML and the validator output, and
# (when AUTOPEN_K8S_RENDERED_DIR is set, e.g. by CI) leaves the rendered file there
# for upload as a build artifact.
#
# Targets: explicit dirs as args; with none, all Kustomize overlays under the
# deploy dir; with none of those, the raw manifest dir itself (pre-migration).
#
# Exit codes (the contract the CI job asserts):
#   0 = every target rendered, schema-valid, and has ZERO blocking policy findings
#   1 = at least one blocking failure (schema error OR blocking policy finding)
#   2 = tooling/usage error (missing tool, unrenderable input, parse error)
set -uo pipefail
K8S_SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"; export K8S_SCRIPT_DIR
# shellcheck source=scripts/_k8s.sh
. "$K8S_SCRIPT_DIR/_k8s.sh"

K8S_VERSION="${AUTOPEN_K8S_VERSION:-1.37.0}"          # full x.y.z — kubeconform rejects bare x.y
REPO_ROOT="$(cd "$K8S_SCRIPT_DIR/.." && pwd)"
K8S_DIR="${AUTOPEN_K8S_DIR:-$REPO_ROOT/deploy/k8s}"
RENDERED_DIR="${AUTOPEN_K8S_RENDERED_DIR:-}"         # CI sets this (artifact); else temp

# --- resolve required tools (missing tool => exit 2) -------------------------
# kubeconform is invoked via its resolved path ($KC); yq/jq are present-checked
# only — the render/policy/canonical helpers resolve those from PATH themselves.
KC="$(require_tool kubeconform 0.8.0)" || { echo "validate-k8s: FATAL: missing kubeconform" >&2; exit 2; }
require_tool yq 4.54.3 >/dev/null || { echo "validate-k8s: FATAL: missing yq" >&2; exit 2; }
require_tool jq 1.7.1  >/dev/null || { echo "validate-k8s: FATAL: missing jq" >&2; exit 2; }

# --- determine targets --------------------------------------------------------
targets=("$@")
if [ "${#targets[@]}" -eq 0 ]; then
  while IFS= read -r k; do targets+=("$(dirname "$k")"); done \
    < <(find "$K8S_DIR" -name kustomization.yaml -o -name kustomization.yml 2>/dev/null)
  if [ "${#targets[@]}" -eq 0 ]; then
    [ -d "$K8S_DIR" ] || { echo "validate-k8s: deploy dir $K8S_DIR not found" >&2; exit 2; }
    targets=("$K8S_DIR")     # pre-migration: validate the raw manifest set directly
  fi
fi

workdir="$(mktemp -d)"
# shellcheck disable=SC2329  # invoked via trap EXIT below
cleanup() { [ -z "$RENDERED_DIR" ] && rm -rf "$workdir"; }
trap cleanup EXIT

blockers=0
tooling_errs=0
for t in "${targets[@]}"; do
  [ -e "$t" ] || { echo "validate-k8s: target '$t' does not exist" >&2; tooling_errs=1; continue; }
  rel="${t#"$REPO_ROOT"/}"
  base="$(basename "$t")"
  rendered="$workdir/rendered-$base.yaml"
  printf '== %s ==\n' "$rel"

  # 1. render
  if ! k8s_render "$t" > "$rendered" 2>"$workdir/render-$base.err"; then
    echo "  RENDER FAIL: $(cat "$workdir/render-$base.err")" >&2
    [ -s "$rendered" ] && sed 's/^/    /' "$rendered" >&2
    tooling_errs=1
    continue
  fi
  # keep a copy for the CI artifact
  if [ -n "$RENDERED_DIR" ]; then
    mkdir -p "$RENDERED_DIR"
    cp "$rendered" "$RENDERED_DIR/${base}.yaml"
  fi
  nres="$(yq -o=json "$rendered" 2>/dev/null | jq -s 'length')"
  printf '  rendered %s resources\n' "${nres:-0}"

  # 2. schema (blocking)
  kc_err="$( "$KC" -strict -kubernetes-version "$K8S_VERSION" "$rendered" 2>&1 )"; kc_rc=$?
  if [ "$kc_rc" -ne 0 ]; then
    echo "  SCHEMA FAIL (kubeconform -strict -kubernetes-version $K8S_VERSION):" >&2
    printf '%s\n' "$kc_err" | sed 's/^/    /' >&2
    sed 's/^/    /' "$rendered" >&2
    blockers=1
    continue
  fi
  printf '  schema OK\n'

  # 3. policy (blocking + advisory)
  pol="$(k8s_policy "$rendered")" || {
    echo "  POLICY ERROR: k8s-policy.jq failed to evaluate" >&2
    sed 's/^/    /' "$rendered" >&2
    tooling_errs=1
    continue
  }
  bc="$(jq -r '.blocking_count' <<<"$pol")"
  ac="$(jq -r '.advisory_count' <<<"$pol")"
  if [ "${bc:-0}" -gt 0 ]; then
    echo "  POLICY FAIL (${bc} blocking, ${ac} advisory):" >&2
    jq -r '.blocking[]'  <<<"$pol" | sed 's/^/    /' >&2
    jq -r '.advisory[]'  <<<"$pol" | sed 's/^/    /' >&2
    sed 's/^/    /' "$rendered" >&2
    blockers=1
  else
    printf '  policy OK (%s advisory)\n' "${ac:-0}"
    [ "${ac:-0}" -gt 0 ] && jq -r '.advisory[]' <<<"$pol" | sed 's/^/    /'
  fi
  echo
done

if [ "$tooling_errs" -ne 0 ]; then
  echo "validate-k8s: RESULT: tooling/usage error (exit 2)" >&2
  exit 2
fi
if [ "$blockers" -ne 0 ]; then
  echo "validate-k8s: RESULT: FAIL — blocking findings (exit 1)" >&2
  exit 1
fi
echo "validate-k8s: RESULT: PASS — all ${#targets[@]} target(s) rendered, schema-valid, no blocking findings"
exit 0
