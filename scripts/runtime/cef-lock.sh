#!/bin/sh
# Writes third_party/cef/cef.lock for the newest CEF stable version that
# has a minimal distribution for both linux64 and linuxarm64, with the
# SHA-256 of both archives (downloaded once to compute it).
#
# Usage: scripts/runtime/cef-lock.sh [CEF_VERSION]   (needs curl and jq)
set -eu
. "$(dirname "$0")/lock.sh"

index=$(mktemp)
work=$(mktemp -d)
trap 'rm -rf "$index" "$work"' EXIT
curl -fsSL --retry 4 -o "$index" https://cef-builds.spotifycdn.com/index.json

minimal() { # minimal PLATFORM VERSION -> file name
  jq -r --arg p "$1" --arg v "$2" \
    '.[$p].versions[] | select(.cef_version == $v) | .files[] | select(.type == "minimal") | .name' "$index"
}
version=${1:-}
if [ -z "$version" ]; then
  # Newest stable linux64 version that linuxarm64 also has.
  for v in $(jq -r '.linux64.versions[] | select(.channel == "stable") | .cef_version' "$index"); do
    if [ -n "$(minimal linuxarm64 "$v")" ] && [ -n "$(minimal linux64 "$v")" ]; then
      version=$v
      break
    fi
  done
fi
[ -n "$version" ] || { echo "cef-lock: no stable version for both platforms" >&2; exit 1; }
chromium=$(jq -r --arg v "$version" '.linux64.versions[] | select(.cef_version == $v) | .chromium_version' "$index")

entries=""
for platform in linux64 linuxarm64; do
  file=$(minimal "$platform" "$version")
  [ -n "$file" ] || { echo "cef-lock: $version has no $platform minimal distribution" >&2; exit 1; }
  url="https://cef-builds.spotifycdn.com/$(printf '%s' "$file" | sed 's/+/%2B/g')"
  echo "cef-lock: downloading $url" >&2
  curl -fsSL --retry 4 -o "$work/$file" "$url"
  sha1=$(jq -r --arg p "$platform" --arg v "$version" \
    '.[$p].versions[] | select(.cef_version == $v) | .files[] | select(.type == "minimal") | .sha1' "$index")
  [ "$(sha1sum "$work/$file" | cut -d' ' -f1)" = "$sha1" ] || { echo "cef-lock: $file: SHA-1 differs from index.json" >&2; exit 1; }
  sum=$(sha256sum "$work/$file" | cut -d' ' -f1)
  entries="$entries${platform}_file = \"$file\"
${platform}_sha256 = \"$sum\"
"
  rm -f "$work/$file"
done

new=$(mktemp)
{
  sed -n '1,/^cef_version/p' "$lock_file" | sed '$d'
  printf 'cef_version = "%s"\nchromium_version = "%s"\n%s' "$version" "$chromium" "$entries"
  sed -n '/^# Freshness exception/,$p' "$lock_file" | sed 's/^\(exception_[a-z_]*\) = ".*"/\1 = ""/'
} >"$new"
cat "$new" >"$lock_file"
rm -f "$new"
echo "cef-lock: $lock_file pins CEF $version (Chromium $chromium)" >&2
cat "$lock_file"
