# nvn build. See specs/architecture/offline-and-packaging.md.
#
#   make build        front end (needs Node.js) + static Go binary in bin/nvn
#   make go-build     Go binary only, embedding the existing web/dist
#   make test         Go and front-end unit tests
#   make lint         gofmt, go vet, generated types, ESLint, Prettier
#   make check        everything CI runs before the end-to-end tests
#   make e2e          end-to-end tests (Firefox) in an offline network namespace
#   make release      release archives in dist/ (VERSION=x.y.z)
#   make runtime      window runtime in dist/runtime-<arch> (Docker; CEF from
#                     cef.lock, or CEF_DIST=/path/to/cef_binary_….tar.xz)

VERSION ?= $(shell git describe --tags --match 'v[0-9]*' --dirty 2>/dev/null | sed 's/^v//')
ifeq ($(VERSION),)
VERSION := 0.0.0-dev
endif
GO ?= go
NPM ?= npm
GOFLAGS_BUILD := -trimpath -ldflags "-s -w -X main.version=$(VERSION)"

export CGO_ENABLED = 0

.PHONY: all build go-build web web-deps test go-test web-test lint fmt-check vet \
	gentypes check-gentypes check-offline check-site reqcheck e2e release check clean runtime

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
	$(GO) run ./tools/genschema
	$(GO) run ./tools/gencodes

check-gentypes:
	$(GO) run ./tools/gentypes -check
	$(GO) run ./tools/genschema -check
	$(GO) run ./tools/gencodes -check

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

check-offline:
	$(GO) run ./tools/offlinecheck web/dist

reqcheck:
	$(GO) run ./tools/reqcheck

check-site:
	$(GO) run ./tools/sitecheck site

e2e: build
	scripts/offline-run.sh sh -c 'cd web && $(NPM) run e2e'

release: web
	chmod +x scripts/release.sh
	scripts/release.sh $(VERSION)

check: lint test build check-offline reqcheck

clean:
	rm -rf bin dist

runtime:
	scripts/runtime/build.sh $(VERSION)
