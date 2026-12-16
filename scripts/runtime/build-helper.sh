#!/bin/bash
# Builds the embedded window's helpers against a CEF distribution
# (specs/cli/embedded-window.md#build, REQ-CLI-014), in the build container
# (scripts/runtime/builder.Dockerfile), where it runs, so that they need
# no glibc symbol version above 2.28:
#
#   build-helper.sh CEF_ARCHIVE SRC OUTDIR [TAGS [DEBUG]]
#
# DEBUG, when given, receives an unstripped copy of nvn-window, which maps
# the addresses of a crash report (addr2line).
#
# nvn-window is the Go program of cmd/nvn-window (cgo, build tags "cef"
# plus TAGS, for example window_test); nvn-window-subprocess is the C
# program of cmd/nvn-window-subprocess. Go comes from $GOROOT (the build
# script mounts the host's toolchain). Both get the RUNPATH of REQ-CLI-013.
set -euo pipefail

archive=${1:?usage: $0 CEF_ARCHIVE SRC OUTDIR [TAGS]}
src=${2:?}
out=${3:?}
tags="cef ${4:-}"
debug=${5:-}

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
tar -C "$work" -xf "$archive" --wildcards '*/include/*' '*/Release/libcef.so'
dist=$(find "$work" -mindepth 1 -maxdepth 1 -type d -name 'cef_binary_*' | head -n 1)
[ -n "$dist" ] || { echo "build-helper: no cef_binary_* directory in $archive" >&2; exit 1; }

rpath='-Wl,--enable-new-dtags,-rpath,$ORIGIN:$ORIGIN/lib'
mkdir -p "$out"
gcc -std=gnu11 -O2 -Wall -I"$dist" -o "$out/nvn-window-subprocess" \
  "$src/cmd/nvn-window-subprocess/main.c" -L"$dist/Release" -lcef "$rpath"
strip --strip-unneeded "$out/nvn-window-subprocess"

export PATH="$GOROOT/bin:$PATH" GOCACHE="$work/gocache" GOPATH="$work/gopath" \
  GOTOOLCHAIN=local GOFLAGS=-mod=readonly CGO_ENABLED=1 \
  CGO_CFLAGS="-g -O2 -I$dist" CGO_LDFLAGS="-L$dist/Release $rpath"
(cd "$src" && go build -trimpath -buildvcs=false -tags "$tags" \
  -o "$work/nvn-window" ./cmd/nvn-window)
if [ -n "$debug" ]; then cp "$work/nvn-window" "$debug"; fi
strip --strip-unneeded -o "$out/nvn-window" "$work/nvn-window"
echo "build-helper: built nvn-window (tags: $tags) and nvn-window-subprocess in $out" >&2
