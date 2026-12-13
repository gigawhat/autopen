# k8s-policy.jq — the policy assertion pipeline (docs/k8s-validation.md §4).
#
# Input: the array of rendered resources produced by `yq -o=json <file> | jq -s`.
# Output: { ok, blocking[], advisory[], blocking_count, advisory_count }.
# `ok` is true iff there are ZERO blocking findings. The caller (k8s_policy /
# validate-k8s.sh) exits non-zero on blocking findings; advisory findings are
# printed for humans but never fail the gate — that is the blocking-vs-advisory
# split that keeps the gate achievable on day one.
#
# Every assertion maps to a requirement:
#   BLOCK  no-latest-image        image must not be :latest            (req. 1)
#   BLOCK  resource-reqs-limits   every container sets cpu+memory req AND limit (req. 2)
#   BLOCK  no-liveness-probe      every container has a livenessProbe  (req. 3)
#   BLOCK  no-readiness-probe     every container has a readinessProbe (req. 3)
#   BLOCK  privileged-container   no securityContext.privileged: true  (req. 4)
#   BLOCK  host-network           no pod-level hostNetwork: true
#   BLOCK  hardcoded-secret       Secret stringData/data must stay __PLACEHOLDER__ (req. 5)
#   ADV    read-only-root-fs      container should set readOnlyRootFilesystem
#   ADV    allow-priv-esc         container should set allowPrivilegeEscalation: false
#   ADV    run-as-non-root        pod should set securityContext.runAsNonRoot
#
# jq gotcha handled: `x // default` returns `default` when x is false OR null,
# so a boolean "good" value of false (allowPrivilegeEscalation) must be tested
# with `== false | not`, never `// true`. See the allow-priv-esc line.

def iswork: (.kind=="Deployment" or .kind=="StatefulSet" or .kind=="DaemonSet" or .kind=="CronJob");
def conts: ((if .kind=="CronJob" then .spec.jobTemplate.spec.containers else .spec.template.spec.containers end) // []);
def wn: (.kind+"/"+(.metadata.name//"?")+"@"+(.metadata.namespace//"?"));
def res_ok: ((.resources.requests.cpu != null) and (.resources.limits.cpu != null)
            and (.resources.requests.memory != null) and (.resources.limits.memory != null));

[ .[] | . as $x
  | ( if ($x | iswork)
        then ( $x | . as $w
               | ( ( $w | conts | map(
                        . as $c
                        | [ (if ((.image//"") | endswith(":latest")) then "BLOCK no-latest-image "+($w|wn)+" "+(.name//"?")+" "+(.image//"?") else empty end),
                            (if ((.securityContext.privileged // false)==true) then "BLOCK privileged-container "+($w|wn)+" "+(.name//"?") else empty end),
                            (if (.livenessProbe==null) then "BLOCK no-liveness-probe "+($w|wn)+" "+(.name//"?") else empty end),
                            (if (.readinessProbe==null) then "BLOCK no-readiness-probe "+($w|wn)+" "+(.name//"?") else empty end),
                            (if ((. | res_ok)==false) then "BLOCK resource-reqs-limits "+($w|wn)+" "+(.name//"?") else empty end),
                            (if ((.securityContext.readOnlyRootFilesystem // false)!=true) then "ADV read-only-root-fs "+($w|wn)+" "+(.name//"?") else empty end),
                            (if ((.securityContext.allowPrivilegeEscalation == false) | not) then "ADV allow-priv-esc "+($w|wn)+" "+(.name//"?") else empty end) ]
                      ) )
                 + [ [ (if (($w.spec.template.spec.hostNetwork // false)==true) then "BLOCK host-network "+($w|wn) else empty end),
                       (if (($w.spec.template.spec.securityContext.runAsNonRoot // false)!=true) then "ADV run-as-non-root "+($w|wn) else empty end) ] ] )
               | (add // [])
               | .[] )
        else ( $x | if (.kind=="Secret")
                    then ( (.stringData // .data // {}) | to_entries[]
                           | select( (.value | tostring | test("^__[A-Z0-9_]+$") | not) )
                           | "BLOCK hardcoded-secret "+(.metadata.name//"?")+"."+(.key) )
                    else empty end )
        end )
  | select(. != null)
]
| { ok:             ([ .[] | select(startswith("BLOCK")) ] | length == 0),
    blocking:       [ .[] | select(startswith("BLOCK")) ],
    advisory:       [ .[] | select(startswith("ADV")) ],
    blocking_count: ([ .[] | select(startswith("BLOCK")) ] | length),
    advisory_count: ([ .[] | select(startswith("ADV")) ] | length) }
