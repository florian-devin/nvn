#!/bin/sh
# Builds and checks the embedded window's runtime for the architecture of
# this machine (REQ-CLI-013, REQ-CLI-014), with Docker:
#
#   scripts/runtime/build.sh VERSION [OUTDIR]     (default dist/runtime-<arch>)
#
# 1. fetch the CEF distribution of cef.lock (or use CEF_DIST) and check it;
# 2. bundle it with the Rocky Linux 8 libraries in the build container;
# 3. check the result in a bare Rocky Linux 8 container.
set -eu

version=${1:?usage: $0 VERSION [OUTDIR]}
root=$(cd "$(dirname "$0")/../.." && pwd)
case "$(uname -m)" in
x86_64) arch=amd64 ;;
aarch64) arch=arm64 ;;
*) echo "runtime: unsupported machine $(uname -m)" >&2; exit 1 ;;
esac
out=${2:-$root/dist/runtime-$arch}
cache=${CEF_CACHE:-$root/dist/cef}
docker=${DOCKER:-docker}
# The bare check container, pinned by digest (multi-architecture index).
bare=docker.io/rockylinux/rockylinux:8.10-minimal@sha256:6d2ede107b4f005a638728711dae05d5fbbfd8abd521cecf5ab61196b361c965

archive=$("$root/scripts/runtime/fetch-cef.sh" "$arch" "$cache")
tools=$(mktemp -d)
trap 'rm -rf "$tools"' EXIT
(cd "$root" && CGO_ENABLED=0 go build -trimpath -o "$tools/winruntime" ./tools/winruntime)

rm -rf "$out"
mkdir -p "$out"
"$docker" build -t nvn-runtime-builder -f "$root/scripts/runtime/builder.Dockerfile" "$root/scripts/runtime"
"$docker" run --rm \
  -v "$root/scripts/runtime:/scripts:ro" -v "$(dirname "$archive"):/cef:ro" -v "$tools:/tools:ro" -v "$out:/out" \
  nvn-runtime-builder /scripts/bundle.sh "/cef/$(basename "$archive")" /out "$version" "$arch" /tools/winruntime
# Files created in the container belong to root: give them back.
"$docker" run --rm -v "$out:/out" nvn-runtime-builder chown -R "$(id -u):$(id -g)" /out

"$docker" run --rm --network none \
  -v "$root/scripts/runtime/check.sh:/check.sh:ro" -v "$tools:/tools:ro" -v "$out:/rt:ro" \
  "$bare" /check.sh /rt /tools/winruntime -version "$version" -arch "$arch"

# Negative test: the same check must fail on a copy that lacks a library
# that libcef.so links, once with the whole check and once with the
# loader check alone, so that a check that silently checks nothing is
# caught.
broken=$(mktemp -d)
cp -a "$out/." "$broken/"
victim=$(ls "$broken/lib" | grep '^libnss3\.so' | head -n 1)
rm "$broken/lib/$victim"
"$tools/winruntime" manifest -dir "$broken" -version "$version" -arch "$arch" -cef x -chromium x
for mode in 0 1; do
  if "$docker" run --rm --network none -e CHECK_LOADER_ONLY=$mode \
    -v "$root/scripts/runtime/check.sh:/check.sh:ro" -v "$tools:/tools:ro" -v "$broken:/rt:ro" \
    "$bare" /check.sh /rt /tools/winruntime >/dev/null 2>&1; then
    echo "runtime: the check passed on a runtime without lib/$victim (CHECK_LOADER_ONLY=$mode)" >&2
    rm -rf "$broken"
    exit 1
  fi
done
rm -rf "$broken"
echo "runtime: the check refuses a runtime without lib/$victim"
echo "runtime: $out"
