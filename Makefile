# nvn build. See specs/architecture/offline-and-packaging.md.
#
#   make build        front end (needs Node.js) + static Go binary in bin/nvn
#   make go-build     Go binary only, embedding the existing web/dist
#   make test         Go and front-end unit tests
#   make lint         gofmt, go vet, generated types, ESLint, Prettier
#   make check        everything CI runs before the end-to-end tests

VERSION ?= $(shell git describe --tags --match 'v[0-9]*' --dirty 2>/dev/null | sed 's/^v//')
ifeq ($(VERSION),)
VERSION := 0.0.0-dev
endif
GO ?= go
NPM ?= npm
GOFLAGS_BUILD := -trimpath -ldflags "-s -w -X main.version=$(VERSION)"

export CGO_ENABLED = 0

.PHONY: all build go-build web web-deps test go-test web-test lint fmt-check vet \
	gentypes check-gentypes check clean

all: build

build: web go-build

go-build:
	$(GO) build $(GOFLAGS_BUILD) -o bin/nvn ./cmd/nvn

web-deps:
	cd web && $(NPM) ci --no-audit --no-fund

web: web/node_modules
	cd web && $(NPM) run build

web/node_modules: web/package-lock.json
	cd web && $(NPM) ci --no-audit --no-fund
	@touch $@

gentypes:
	$(GO) run ./tools/gentypes

check-gentypes:
	$(GO) run ./tools/gentypes -check

test: go-test web-test

go-test:
	$(GO) test ./...

web-test: web/node_modules
	cd web && $(NPM) test

vet:
	$(GO) vet ./...

fmt-check:
	@out=$$(gofmt -l $$(find . -name '*.go' -not -path './vendor/*' -not -path './web/node_modules/*')); \
	if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi

lint: fmt-check vet check-gentypes web/node_modules
	cd web && $(NPM) run typecheck && $(NPM) run lint

check: lint test build

clean:
	rm -rf bin dist
