#!/bin/sh
# Fetches the CEF minimal distribution named in third_party/cef/cef.lock
# for one architecture and checks its SHA-256 (REQ-CLI-014).
#
# Usage: scripts/runtime/fetch-cef.sh amd64|arm64 OUTDIR
# Prints the path of the archive. With CEF_DIST=/path/to/cef_binary_….tar.bz2
# no download is made: the given file is checked and used (offline builds).
set -eu
. "$(dirname "$0")/lock.sh"

arch=${1:?usage: $0 amd64|arm64 OUTDIR}
out=${2:?usage: $0 amd64|arm64 OUTDIR}
platform=$(cef_platform "$arch")
file=$(lock_get "${platform}_file")
sum=$(lock_get "${platform}_sha256")
if [ -z "$file" ] || [ -z "$sum" ]; then
  echo "fetch-cef: $lock_file has no ${platform}_file or ${platform}_sha256; run scripts/runtime/cef-lock.sh" >&2
  exit 1
fi
mkdir -p "$out"
dest="$out/$file"
if [ -n "${CEF_DIST:-}" ]; then
  [ "$(basename "$CEF_DIST")" = "$file" ] || {
    echo "fetch-cef: CEF_DIST is $(basename "$CEF_DIST"), cef.lock names $file" >&2
    exit 1
  }
  dest=$CEF_DIST
elif [ ! -f "$dest" ]; then
  # The file name has "+" signs, which the CDN wants encoded.
  url="https://cef-builds.spotifycdn.com/$(printf '%s' "$file" | sed 's/+/%2B/g')"
  echo "fetch-cef: downloading $url" >&2
  curl -fsSL --retry 4 -o "$dest.part" "$url"
  mv "$dest.part" "$dest"
fi
got=$(sha256sum "$dest" | cut -d' ' -f1)
if [ "$got" != "$sum" ]; then
  echo "fetch-cef: $file: SHA-256 $got does not match cef.lock ($sum)" >&2
  [ -n "${CEF_DIST:-}" ] || rm -f "$dest"
  exit 1
fi
echo "$dest"
