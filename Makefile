# Convenience wrapper for the AGENTS.md gate commands (A-48, optional — the
# commands in PLAN.md §Verification Strategy are the gate, not this file).
.PHONY: mod-download build vet lint test-race fmt check

mod-download:
	go mod download

build:
	go build ./...

vet:
	go vet ./...

lint:
	golangci-lint run

test-race:
	go test -race ./...

fmt:
	gofmt -l .

check: mod-download build vet lint test-race fmt

# k8s manifest toolchain (C14 — scripts/*, docs/k8s-validation.md). No cluster
# required. Optional: K8S_TARGETS="deploy/k8s/overlays/prod ..." (validate-k8s
# with no args checks base + every overlay); K8S_BASELINE for parity.
.PHONY: render-k8s validate-k8s parity-k8s

render-k8s:
	scripts/render-k8s.sh $(or $(K8S_TARGETS),deploy/k8s/overlays/prod)

validate-k8s:
	scripts/validate-k8s.sh $(K8S_TARGETS)

parity-k8s:
	scripts/parity-diff.sh $(or $(K8S_BASELINE),test/k8s-baseline/base.yaml) $(or $(K8S_TARGETS),deploy/k8s/base)
