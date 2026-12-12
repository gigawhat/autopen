#!/usr/bin/env bash
# _k8s.sh — shared helpers for the k8s manifest validation toolchain (component C14).
#
# Sourced by render-k8s.sh, validate-k8s.sh and parity-diff.sh. Not meant to run
# standalone. The caller MUST set K8S_SCRIPT_DIR (the directory containing this
# file) before sourcing, so sibling .jq filters resolve regardless of CWD.
#
# Toolchain is download-only and version-pinned (see docs/k8s-validation.md §2):
# the Forgejo runner image ships git+curl only (no sudo/apt), so CI fetches each
# single binary into $K8S_TOOLS_DIR and prepends it to PATH. Locally the same
# names resolve from PATH (e.g. homebrew). We never depend on a package manager.

: "${K8S_SCRIPT_DIR:?_k8s.sh: caller must set K8S_SCRIPT_DIR before sourcing}"

# require_tool <name> [pinned-semver]
# Resolve <name> from PATH, then $K8S_TOOLS_DIR. Echo the resolved path on stdout;
# return 2 if absent, else 0. Warn (stderr) when the installed version differs from
# the pin so a drifted tool is visible without failing the gate.
require_tool() {
  local name="$1" pin="${2:-}" t v=""
  t="$(command -v "$name" 2>/dev/null || true)"
  if [ -z "$t" ] && [ -n "${K8S_TOOLS_DIR:-}" ] && [ -x "$K8S_TOOLS_DIR/$name" ]; then
    t="$K8S_TOOLS_DIR/$name"
  fi
  if [ -z "$t" ]; then
    echo "k8s-tools: required tool '$name' not found (install it or set K8S_TOOLS_DIR)" >&2
    return 2
  fi
  case "$name" in
    kubeconform) v="$("$t" --version 2>/dev/null | grep -oE '[0-9]+\.[0-9]+\.[0-9]+' | head -1)" ;;
    kube-linter) v="$("$t" version   2>/dev/null | grep -oE '[0-9]+\.[0-9]+\.[0-9]+' | head -1)" ;;
    yq)          v="$("$t" --version 2>/dev/null | grep -oE 'v[0-9]+\.[0-9]+\.[0-9]+' | head -1 | sed 's/^v//')" ;;
    jq)          v="$("$t" --version 2>/dev/null | grep -oE '[0-9]+\.[0-9]+\.[0-9]+' | head -1)" ;;
    kustomize)   v="$("$t" version   2>/dev/null | grep -oE 'v[0-9]+\.[0-9]+\.[0-9]+' | head -1 | sed 's/^v//')" ;;
  esac
  if [ -n "$pin" ] && [ -n "$v" ] && [ "$v" != "$pin" ]; then
    echo "k8s-tools: WARNING: $name is $v (pinned $pin) — behavior may differ" >&2
  fi
  printf '%s\n' "$t"
  return 0
}

# k8s_render <overlay-or-dir>  -> rendered multi-doc YAML on stdout.
# Two modes:
#   * a Kustomize overlay (contains kustomization.yaml|yml)  -> `kustomize build`
#   * a directory of raw single-doc manifests (pre-migration) -> joined with '---'
# Return 2 if no renderer is available or the input is not renderable.
k8s_render() {
  local t="$1" f found=0
  if [ -f "$t/kustomization.yaml" ] || [ -f "$t/kustomization.yml" ]; then
    # NB: the standalone `kustomize` takes `build`, but `kubectl kustomize` in
    # kubectl >=1.29 does NOT (it is `kubectl kustomize <dir>`); passing `build`
    # makes kustomize treat the literal string "build" as the directory. Use the
    # right form for whichever binary resolves.
    if command -v kustomize >/dev/null 2>&1; then
      kustomize build "$t"; return $?
    elif command -v kubectl >/dev/null 2>&1; then
      kubectl kustomize "$t"; return $?
    else
      echo "k8s_render: $t is a Kustomize overlay but neither kustomize nor kubectl is on PATH" >&2
      return 2
    fi
  fi
  # Pre-migration raw dir: join single-doc manifests with '---'. Unmatched glob
  # literals (e.g. an absent *.yml) are skipped by the -e guard — portable across
  # bash 3.2 (macOS system) and 4/5 (CI) without nullglob/array-set-u pitfalls.
  for f in "$t"/*.yaml "$t"/*.yml; do
    [ -e "$f" ] || continue
    printf -- '---\n'
    cat "$f"
    found=1
  done
  [ "$found" -eq 1 ] || { echo "k8s_render: $t has no kustomization.yaml and no *.yaml/*.yml manifests" >&2; return 2; }
  return 0
}

# k8s_canonical <multi-doc-yaml-file>  -> canonical JSON array on stdout.
# Drops API-server/volatile fields, drops null values, sorts documents by
# (apiVersion, kind, name); keys are sorted by the caller's `jq -S`. Apply the
# SAME filter to both sides of a parity diff so only real differences surface.
k8s_canonical() {
  yq -o=json "$1" 2>/dev/null | jq -S -s -f "$K8S_SCRIPT_DIR/k8s-canonical.jq"
}

# k8s_policy <rendered-yaml-file>  -> findings JSON on stdout.
# Runs the blocking+advisory assertion pipeline (k8s-policy.jq). Returns jq's
# exit status (0 on success, 3 on a jq parse/eval error); the caller inspects
# .ok / .blocking_count to decide the gate result.
k8s_policy() {
  yq -o=json "$1" 2>/dev/null | jq -s -f "$K8S_SCRIPT_DIR/k8s-policy.jq"
}
