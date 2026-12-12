#!/usr/bin/env bash
# render-k8s.sh <overlay-or-dir> [out-file]
#
# Render a Kustomize overlay (or a directory of raw manifests, pre-migration) to a
# single multi-doc YAML stream. Writes to <out-file> when given, else stdout.
# This is the render half of the validation toolchain; validate-k8s.sh calls it.
#
# Exit codes: 0 = rendered; 2 = no renderer / input not renderable (see _k8s.sh).
set -euo pipefail
K8S_SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"; export K8S_SCRIPT_DIR
# shellcheck source=scripts/_k8s.sh
. "$K8S_SCRIPT_DIR/_k8s.sh"

overlay="${1:?usage: render-k8s.sh <overlay-or-dir> [out-file]}"
out="${2:-}"

if [ -n "$out" ]; then
  k8s_render "$overlay" > "$out"
else
  k8s_render "$overlay"
fi
