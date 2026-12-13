# autopen

**autopen** is a break-glass pull request approval service for GitHub. When an emergency
change is blocked by required reviews, the on-call engineer signs in, pastes a PR URL and a
reason, and the service approves the PR on GitHub — instead of waiting hours for a human
reviewer or bypassing branch protection in an opaque, unaudited way.

It is a single **stateless Go binary** with a server-rendered web UI, deployed as one k8s
Deployment. There is no database, no alerting, and no merge action: the only write is the
App's approval, and every request emits exactly one structured JSON audit event to stdout,
collected by the cluster log pipeline — the audit system of record.

- [docs/PRD.md](docs/PRD.md) — product definition (scope, requirements, risks)
- [docs/PLAN.md](docs/PLAN.md) — implementation plan (the contract of record)
- [docs/runbook.md](docs/runbook.md) — operations: App creation, k8s deployment, log pipeline
- [AGENTS.md](AGENTS.md) — developer/agent guidance · [LICENSE](LICENSE) — Apache-2.0

## How it works

1. A user with **at least write access** to the repository signs in through a new standalone
   GitHub App (OAuth, `read:user` — identity only; all repo actions use the App's installation
   token).
2. The user submits a PR URL (`https://github.com/{owner}/{repo}/pull/{n}`) and a reason
   (10–5000 characters).
3. The service runs an ordered check pipeline — installation → PR state → author (if enabled)
   → permission → idempotency → cooldowns — and either approves the PR via the App or renders
   a coded denial: `NOT_INSTALLED`, `NO_WRITE_ACCESS`, `PR_NOT_OPEN`, `NOT_AUTHOR`,
   `ALREADY_APPROVED`, `COOLDOWN`, `RATE_LIMITED`, `ERROR`.
4. Every request emits exactly one audit event; the review body carries the requester, reason,
   request ID, and a `🚨 break-glass` marker.

Targets: definitive outcome within 30 s for 100 % of requests (KPI 1), p95
submit→approval < 10 s (KPI 2), zero approvals for non-writers (KPI 3).

## Quickstart

1. **Create and install the GitHub App.** Register the App (permissions: Pull requests
   Read & Write + Metadata Read; user scope `read:user`) and install it on your repositories —
   full steps in [docs/runbook.md](docs/runbook.md), §1–2. Only repos where the App is
   installed are in scope.
2. **Deploy the service.** Render the environment from the Kustomize overlay
   (`kubectl kustomize deploy/k8s/overlays/prod`), substitute the `__UPPER_SNAKE_PLACEHOLDER__`
   tokens in the rendered stream (the placeholder table is in the runbook's deployment section),
   and `kubectl apply` the result. TLS is required end to end (`Secure` cookies).
3. **Break the glass.** Open the web UI, sign in with GitHub, paste the PR URL and reason,
   submit. On success you get a link to the review the App created; a denial shows the
   machine-readable code and a human message.
4. **Where the logs go.** The service writes its audit events to **stdout**; a node log agent
   ships them to the cluster log pipeline, which must provide retention ≥ 13 months,
   immutability, and high availability (runbook §5). Query the pipeline for the audit trail —
   the service persists nothing.

## Development

Gate commands (from [AGENTS.md](AGENTS.md)):

```sh
go build ./...      # build
go test ./...       # unit + httptest integration
golangci-lint run   # lint
```

`make check` runs the full set (build, vet, lint, `-race` tests, gofmt). The `Makefile` is a
convenience wrapper; the command set in `docs/PLAN.md` §Verification Strategy is the gate.

K8s manifests validate through the **same entrypoint locally and in CI** (no cluster
required; `kustomize`, `kubeconform`, `yq` and `jq` on `PATH` — e.g. via homebrew, at the
pinned versions in [docs/k8s-validation.md](docs/k8s-validation.md) §2):

```sh
scripts/validate-k8s.sh            # render every overlay + schema (-strict) + policy; exit 0 = green
make validate-k8s                  # the same entrypoint via the Makefile
scripts/parity-diff.sh test/k8s-baseline/base.yaml deploy/k8s/base   # migration parity
```

## Dependencies

| Dependency | Role |
|---|---|
| Go 1.27 stdlib (`net/http`, `html/template`, `log/slog`, `crypto/aes`+GCM, `embed`) | routing, SSR UI, JSON audit logging, session crypto |
| `google/go-github` v93.0.0 | GitHub REST (PR fetch, approval) |
| `shurcooL/githubv4` | GitHub GraphQL (installation, collaborator roles) |
| `golang.org/x/time` v0.16.0 | cooldown token buckets + HTTP-level limiter |
| `prometheus/client_golang` v1.25.0 | `/metrics` on the same listener |

**Note:** `prometheus/client_golang` is the **sole addition** to the dependency list in
[AGENTS.md](AGENTS.md) (stdlib + go-github + githubv4 + x/time). It is accepted by the MVP
scope audit (assumption A-23) for REQ-45 self-monitoring metrics and recorded in `go.mod`;
it serves only `/metrics` (in-cluster scraping) — no alerting (OOS-4) and no tracing (OOS-21).
