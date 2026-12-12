#!/usr/bin/env bash
# parity-diff.sh <baseline-multi-doc-yaml> <overlay-or-dir>
#
# Render-parity regression check (docs/k8s-validation.md §5): prove the Kustomize
# migration is behavior-preserving. It canonicalizes BOTH the captured
# pre-migration baseline and the post-migration render to the same form (volatile
# fields dropped, keys sorted, documents sorted by identity) and diffs them.
# Because the diff is on canonical form, reordering is invisible but a selector or
# label mutation is not — a behavior change always surfaces.
#
# Exit: 0 = canonical forms identical (parity holds); 1 = differs; 2 = tooling.
set -uo pipefail
K8S_SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"; export K8S_SCRIPT_DIR
# shellcheck source=scripts/_k8s.sh
. "$K8S_SCRIPT_DIR/_k8s.sh"

baseline="${1:?usage: parity-diff.sh <baseline-multi-doc-yaml> <overlay-or-dir>}"
post="${2:?usage: parity-diff.sh <baseline-multi-doc-yaml> <overlay-or-dir>}"

require_tool yq 4.54.3 >/dev/null || { echo "parity-diff: missing yq" >&2; exit 2; }
require_tool jq 1.7.1  >/dev/null || { echo "parity-diff: missing jq" >&2; exit 2; }

[ -f "$baseline" ] || { echo "parity-diff: baseline '$baseline' not found" >&2; exit 2; }
[ -e "$post" ]     || { echo "parity-diff: post-migration target '$post' not found" >&2; exit 2; }

workdir="$(mktemp -d)"; trap 'rm -rf "$workdir"' EXIT

# render the post-migration target (kustomize overlay or raw dir)
if ! k8s_render "$post" > "$workdir/post.yaml" 2> "$workdir/render.err"; then
  echo "parity-diff: post-migration render of '$post' failed:" >&2
  sed 's/^/    /' "$workdir/render.err" >&2
  exit 2
fi

# canonicalize both sides identically
if ! k8s_canonical "$baseline"           > "$workdir/base.json"; then
  echo "parity-diff: could not canonicalize baseline '$baseline'" >&2; exit 2
fi
if ! k8s_canonical "$workdir/post.yaml"  > "$workdir/post.json"; then
  echo "parity-diff: could not canonicalize render of '$post'" >&2; exit 2
fi

if diff -u "$workdir/base.json" "$workdir/post.json" > "$workdir/par.diff"; then
  echo "parity-diff: PARITY OK — '$post' matches baseline '$baseline' (behavior-preserving)"
  exit 0
fi

echo "parity-diff: PARITY FAIL — '$post' differs from baseline '$baseline':" >&2
sed 's/^/    /' "$workdir/par.diff" >&2
exit 1
