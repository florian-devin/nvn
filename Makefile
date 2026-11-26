# nvn build. See specs/architecture/offline-and-packaging.md.

VERSION ?= $(shell git describe --tags --match 'v[0-9]*' --dirty 2>/dev/null | sed 's/^v//')
ifeq ($(VERSION),)
VERSION := 0.0.0-dev
endif
GO ?= go
GOFLAGS_BUILD := -trimpath -ldflags "-s -w -X main.version=$(VERSION)"

export CGO_ENABLED = 0

.PHONY: all build go-build test vet fmt-check clean

all: build

build: go-build

go-build:
	$(GO) build $(GOFLAGS_BUILD) -o bin/nvn ./cmd/nvn

test:
	$(GO) test ./...

vet:
	$(GO) vet ./...

fmt-check:
	@out=$$(gofmt -l $$(find . -name '*.go' -not -path './vendor/*' -not -path './web/node_modules/*')); \
	if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi

clean:
	rm -rf bin dist
