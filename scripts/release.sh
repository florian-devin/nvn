#!/bin/sh
# Builds the release archives (specs/architecture/offline-and-packaging.md):
#
#   dist/nvn-<version>-linux-amd64.tar.gz   nvn, README.md, THIRD_PARTY_NOTICES.md,
#                                           schema/, share/man/man1/nvn.1, share/completions/
#   dist/nvn-<version>-linux-arm64.tar.gz
#   dist/nvn-<version>-src.tar.gz       sources with a prebuilt web/dist
#   dist/SHA256SUMS
#
# Usage: scripts/release.sh VERSION    (web/dist must be built already)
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

for arch in amd64 arm64; do
  name="nvn-$version-linux-$arch"
  dir="$work/$name"
  mkdir -p "$dir"
  CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -trimpath \
    -ldflags "-s -w -X main.version=$version" -o "$dir/nvn" ./cmd/nvn
  cp docs/release/README.md "$dir/README.md"
  cp web/dist/THIRD_PARTY_NOTICES.md "$dir/THIRD_PARTY_NOTICES.md"
  if [ -f LICENSE ]; then cp LICENSE "$dir/LICENSE"; fi
  mkdir -p "$dir/schema"
  cp docs/schema/nvn.result-1.json "$dir/schema/nvn.result-1.json"
  # Man page and completion scripts, generated from the option table.
  go run ./tools/gendocs -version "$version" -date "$(printf '%s' "$mtime" | cut -c1-10)" -o "$dir"
  tarc "$out/$name.tar.gz" "$work" "$name"
  echo "release: $out/$name.tar.gz"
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

(cd "$out" && sha256sum nvn-"$version"-*.tar.gz >SHA256SUMS)
echo "release: $out/SHA256SUMS"
