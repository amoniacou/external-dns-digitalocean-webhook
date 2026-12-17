.PHONY: build test mutation mutation-report lint lint-fix deps clean docker-build run release snapshot help

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo "none")
DATE ?= $(shell date -u +"%Y-%m-%dT%H:%M:%SZ")

LDFLAGS := -s -w \
	-X main.version=$(VERSION) \
	-X main.commit=$(COMMIT) \
	-X main.date=$(DATE)

GOOZE = go run gooze.dev/pkg/gooze@v1.9.0
PKG ?= ./...
BASE ?= HEAD
MUTATION_WORKERS ?= 8
MUTATION_MEMORY ?= 1024
MUTATION_TIMEOUT ?= 60
MUTATION_SCOPE = $(if $(CHANGED),./...,$(PKG))
MUTATION_ID = $(if $(CHANGED),changed,$(subst /,-,$(subst ...,all,$(patsubst ./%,%,$(PKG)))))
MUTATION_OUT = logs/mutation/$(MUTATION_ID)
MUTATION_RUN = $(HOME)/.cache/external-dns-digitalocean-webhook-mutation/$(MUTATION_ID)

## build: Build the binary
build:
	go build -ldflags="$(LDFLAGS)" -o bin/webhook ./cmd/webhook

## test: Run tests
test:
	go test -v -race -cover $(PKG)

mutation:
	rm -rf $(MUTATION_RUN)
	mkdir -m 700 -p $(MUTATION_RUN) $(MUTATION_OUT)
	trap 'rm -rf $(MUTATION_RUN)' EXIT; \
	TMPDIR=$(MUTATION_RUN) $(GOOZE) run $(MUTATION_SCOPE) $(if $(CHANGED),--diff $(BASE)) $(if $(NOCACHE),--no-cache) \
		-p $(MUTATION_WORKERS) --mutation-timeout $(MUTATION_TIMEOUT) --mutation-memory $(MUTATION_MEMORY) \
		-o $(MUTATION_OUT)/reports --log-output $(MUTATION_OUT)/run.log; \
	status=$$?; \
	$(MAKE) --no-print-directory mutation-report; \
	exit $$status

mutation-report:
	$(GOOZE) report view -o $(MUTATION_OUT)/reports --by-line $(MUTATION_SCOPE) > $(MUTATION_OUT)/report.txt
	@echo "Mutation report: $(MUTATION_OUT)/report.txt"

## lint: Run linter
lint:
	golangci-lint run

## lint-fix: Run linter and fix issues
lint-fix:
	golangci-lint run --fix

deps:
	go get $$(go mod edit -json | jq -r '.Require[] | select(.Indirect | not) | .Path + "@latest"')
	go mod tidy

## clean: Remove build artifacts
clean:
	rm -rf bin/
	rm -rf dist/

## docker-build: Build docker image using GoReleaser artifacts
docker-build:
	goreleaser build --snapshot --clean
	docker build \
		--build-arg VERSION=$(VERSION) \
		-t external-dns-digitalocean-webhook:$(VERSION) .

## run: Run the webhook locally
run: build
	DO_TOKEN=$${DO_TOKEN} ./bin/webhook --log-level=debug

## release: Create a new release (requires GITHUB_TOKEN)
release:
	goreleaser release --clean

## snapshot: Create a snapshot release
snapshot:
	goreleaser release --snapshot --clean --skip=publish

## help: Show this help message
help:
	@echo "Usage: make [target]"
	@echo ""
	@echo "Targets:"
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*?## "}; {printf "\033[36m%-20s\033[0m %s\n", $$1, $$2}'

.DEFAULT_GOAL := build
