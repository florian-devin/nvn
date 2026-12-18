#!/bin/sh
# Builds the release archives (specs/architecture/offline-and-packaging.md,
# specs/cli/embedded-window.md#archives):
#
#   dist/nvn-<version>-linux-<arch>.tar.xz      full archive: bin/nvn and the
#                                               window runtime in libexec/nvn/,
#                                               README.md, LICENSE, notices,
#                                               schema/, share/man, share/completions,
#                                               share/nvn/agents
#   dist/nvn-cli-<version>-linux-<arch>.tar.gz  nvn alone with the same documents
#   dist/nvn-<version>-src.tar.gz               sources with a prebuilt web/dist
#   dist/SHA256SUMS
#
# for arch amd64 and arm64.
#
# Usage: scripts/release.sh VERSION    (web/dist must be built already)
#
# NVN_RUNTIME_AMD64 and NVN_RUNTIME_ARM64 name the window runtimes built
# for this version (scripts/runtime/build.sh VERSION); the script fails
# when one does not pass "winruntime check" for this version and
# architecture. NVN_RELEASE_CLI_ONLY=1 builds no full archive (local
# builds without a runtime); such a set is never published.
set -eu

version=${1:?usage: $0 VERSION}
root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root"

if [ ! -f web/dist/index.html ]; then
  echo "release: web/dist is not built; run make web first" >&2
  exit 1
fi
go run ./tools/offlinecheck web/dist

out="$root/dist"
mkdir -p "$out"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# Reproducible archives: fixed order, owner and modification time.
mtime=$(git log -1 --format=%cI 2>/dev/null || echo 2026-01-01T00:00:00Z)
tarc() { # tarc ARCHIVE DIR NAME
  tar --sort=name --mtime="$mtime" --owner=0 --group=0 --numeric-owner \
    -C "$2" -cf - "$3" | gzip -n -9 >"$1"
}

tarx() { # tarx ARCHIVE DIR NAME: xz with a fixed block size, so that
  # the output does not depend on the number of threads.
  tar --sort=name --mtime="$mtime" --owner=0 --group=0 --numeric-owner \
    -C "$2" -cf - "$3" | xz -6 -T0 --block-size=16MiB >"$1"
}

if [ "${NVN_RELEASE_CLI_ONLY:-0}" != 1 ]; then
  for arch in amd64 arm64; do
    case $arch in
    amd64) rt=${NVN_RUNTIME_AMD64:-} ;;
    arm64) rt=${NVN_RUNTIME_ARM64:-} ;;
    esac
    if [ -z "$rt" ]; then
      echo "release: no window runtime for $arch (NVN_RUNTIME_$(echo $arch | tr a-z A-Z)); set NVN_RELEASE_CLI_ONLY=1 to build nvn-cli only" >&2
      exit 1
    fi
    go run ./tools/winruntime check -dir "$rt" -version "$version" -arch "$arch" -helpers
  done
fi

# docs DIR ARCH: nvn's documents, next to the binary or above bin/.
docs() {
  cp docs/release/README.md "$1/README.md"
  cp web/dist/THIRD_PARTY_NOTICES.md "$1/THIRD_PARTY_NOTICES.md"
  cp LICENSE "$1/LICENSE"
  mkdir -p "$1/schema"
  cp docs/schema/nvn.result-1.json "$1/schema/nvn.result-1.json"
  # Man page and completion scripts, generated from the option table,
  # and the agent skill embedded in nvn.
  go run ./tools/gendocs -version "$version" -date "$(printf '%s' "$mtime" | cut -c1-10)" -o "$1"
}

for arch in amd64 arm64; do
  CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -trimpath \
    -ldflags "-s -w -X main.version=$version" -o "$work/nvn-$arch" ./cmd/nvn

  name="nvn-cli-$version-linux-$arch"
  dir="$work/$name"
  mkdir -p "$dir"
  cp "$work/nvn-$arch" "$dir/nvn"
  docs "$dir"
  tarc "$out/$name.tar.gz" "$work" "$name"
  echo "release: $out/$name.tar.gz"

  [ "${NVN_RELEASE_CLI_ONLY:-0}" != 1 ] || continue
  case $arch in
  amd64) rt=$NVN_RUNTIME_AMD64 ;;
  arm64) rt=$NVN_RUNTIME_ARM64 ;;
  esac
  name="nvn-$version-linux-$arch"
  dir="$work/$name"
  mkdir -p "$dir/bin" "$dir/libexec/nvn"
  cp "$work/nvn-$arch" "$dir/bin/nvn"
  cp -a "$rt/." "$dir/libexec/nvn/"
  docs "$dir"
  # The archive's own copy passes the check too (modes, links, MANIFEST).
  go run ./tools/winruntime check -dir "$dir/libexec/nvn" -version "$version" -arch "$arch" -helpers
  tarx "$out/$name.tar.xz" "$work" "$name"
  echo "release: $out/$name.tar.xz"
done

# Source archive: the committed tree plus the prebuilt front end, so that a
# machine with Go but without Node.js or network can build nvn (REQ-GEN-006).
src="nvn-$version-src"
mkdir -p "$work/$src"
git archive --format=tar HEAD | tar -C "$work/$src" -xf -
mkdir -p "$work/$src/web/dist"
cp -R web/dist/. "$work/$src/web/dist/"
tarc "$out/$src.tar.gz" "$work" "$src"
echo "release: $out/$src.tar.gz"

(cd "$out" && sha256sum nvn-*"$version"-*.tar.* >SHA256SUMS)
echo "release: $out/SHA256SUMS"
