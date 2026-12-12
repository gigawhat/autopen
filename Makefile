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
