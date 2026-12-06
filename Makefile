.PHONY: build test vet clean tree-bootstrap tree-teardown

GO ?= go

build:
	CGO_ENABLED=0 $(GO) build ./cmd/packrat

test:
	$(GO) test -race -count=1 ./...

vet:
	$(GO) vet ./...

clean: tree-teardown

tree-bootstrap:
	@./scripts/tree-bootstrap.sh

tree-teardown:
	@./scripts/tree-teardown.sh
