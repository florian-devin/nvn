#!/bin/sh
# Fails when the pinned Chromium major version is more than one behind the
# CEF stable channel (REQ-CLI-014), unless cef.lock records an exception
# (reason, date and who accepted it). Usage: scripts/runtime/cef-freshness.sh
set -eu
. "$(dirname "$0")/lock.sh"

pinned=$(lock_get chromium_version)
[ -n "$pinned" ] || { echo "cef-freshness: cef.lock pins no version" >&2; exit 1; }
latest=$(curl -fsSL --retry 4 https://cef-builds.spotifycdn.com/index.json |
  jq -r '[.linux64.versions[] | select(.channel == "stable") | .chromium_version][0]')
pm=${pinned%%.*}
lm=${latest%%.*}
echo "cef-freshness: pinned Chromium $pinned, stable $latest"
if [ $((lm - pm)) -le 1 ]; then
  exit 0
fi
reason=$(lock_get exception_reason)
date=$(lock_get exception_date)
by=$(lock_get exception_accepted_by)
if [ -n "$reason" ] && [ -n "$date" ] && [ -n "$by" ]; then
  echo "cef-freshness: $((lm - pm)) major versions behind; exception of $date accepted by $by: $reason"
  exit 0
fi
echo "cef-freshness: the pinned Chromium is $((lm - pm)) major versions behind stable; update cef.lock (scripts/runtime/cef-lock.sh) or record an exception" >&2
exit 1
