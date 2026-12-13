# k8s-canonical.jq — canonical form for parity diffs (docs/k8s-validation.md §5).
#
# Input: the array of rendered resources produced by `yq -o=json <file> | jq -s`.
# The filter:
#   1. drops API-server-generated / volatile fields (present on a live `apply`
#      but never in source manifests) so a snapshot captured from a cluster still
#      normalizes to the same form as source;
#   2. drops null-valued keys (absent vs explicit-null must compare equal);
#   3. sorts documents by identity (apiVersion, kind, name) so file order and
#      `kustomize build` ordering are irrelevant.
# Object keys are sorted by the caller's `jq -S`. The SAME filter is applied to
# BOTH sides of a parity diff, so only genuine field changes produce a diff.
#
# NOTE on sort keys: `// ""` is safe here because apiVersion/kind/name are strings
# (never the boolean false), so jq's alternative operator cannot corrupt them the
# way it does for boolean fields (see k8s-policy.jq).

def delvol:
  del(.status,
      .metadata.creationTimestamp,
      .metadata.uid,
      .metadata.resourceVersion,
      .metadata.generation,
      .metadata.selfLink,
      .metadata.managedFields);

map( delvol | with_entries( select(.value != null) ) )
| sort_by([.apiVersion // "", .kind // "", .metadata.name // ""])
