#!/bin/sh
# Runs the window helper of a runtime once, in the bare Rocky Linux 8
# container (no X11, NSS or fonts outside the runtime), against an X server
# of another container (DISPLAY), and checks the debugging port
# (REQ-CLI-022) and the protocol on file descriptor 3 (REQ-CLI-015):
#
#   helper-check.sh RUNTIME NVN closed|open [SANDBOX]
#
# NVN is a static nvn binary, started with --no-browser for the page. The
# helper gets the URL on stdin and --remote-debugging-port=9222 on its
# command line: a release helper must not open the port ("closed"); a
# window_test helper must ("open"), which proves the check can fail. The
# helper must report "ready", then exit with code 0 once stdin is closed.
# SANDBOX, when given, is the sandbox the "ready" message must report
# (namespace or off, REQ-CLI-019).
#
# With "open" (a window_test helper), a second run uses --close-after-load:
# the helper must report "closed" by itself, and stdin is then closed at
# once, while CEF shuts down; the helper must still exit with code 0.
set -eu

rt=${1:?usage: $0 RUNTIME NVN closed|open [SANDBOX]}
nvn=${2:?}
want=${3:?}
sandbox=${4:-}
port_hex=2406 # 9222

work=$(mktemp -d)
fail() {
  echo "helper-check: $*" >&2
  for f in "$work"/events "$work"/helper.err "$work"/priv/cef.log "$work"/nvn.out; do
    [ -s "$f" ] || continue
    echo "--- $f ($(wc -l <"$f") lines)" >&2
    if [ "$(wc -l <"$f")" -gt 120 ]; then
      head -n 60 "$f" >&2
      echo "[...]" >&2
    fi
    tail -n 60 "$f" >&2
  done
  exit 1
}

mkdir -p "$work/home" "$work/priv/home" "$work/priv/tmp" "$work/priv/config" "$work/priv/cache" "$work/priv/data"
HOME="$work/home" TMPDIR="$work" XDG_CONFIG_HOME="$work/home/.config" \
  "$nvn" --no-browser --idle-timeout 0 >"$work/nvn.out" 2>&1 &
nvn_pid=$!
url=""
i=0
while [ -z "$url" ] && [ $i -lt 100 ]; do
  url=$(grep -o 'http://127\.0\.0\.1:[0-9]*/?t=[0-9a-f]*' "$work/nvn.out" | head -n 1 || true)
  i=$((i + 1))
  sleep 0.1
done
[ -n "$url" ] || fail "nvn printed no URL"
# The user guide: a page nvn serves without the built front end
# (web/dist), so that an HTTP error page does not count as a start.
url=$(echo "$url" | sed 's|/?t=|/docs?t=|')

listening() {
  grep -Eq "^ *[0-9]+: [0-9A-F]+:$port_hex [0-9A-F]+:0000 0A " /proc/net/tcp /proc/net/tcp6
}
listening && fail "port 9222 is in use before the helper starts"

# The private environment of REQ-CLI-023.
mkfifo "$work/in"
exec 4<>"$work/in"
env -i PATH=/usr/bin:/bin DISPLAY="${DISPLAY:?}" \
  HOME="$work/priv/home" TMPDIR="$work/priv/tmp" XDG_CONFIG_HOME="$work/priv/config" \
  XDG_CACHE_HOME="$work/priv/cache" XDG_DATA_HOME="$work/priv/data" \
  GIO_MODULE_DIR="$rt/gio-modules" GSETTINGS_BACKEND=memory FONTCONFIG_FILE="$rt/fonts/fonts.conf" \
  "$rt/nvn-window" "$work/priv" --remote-debugging-port=9222 \
  <"$work/in" 3>"$work/events" >"$work/helper.err" 2>&1 4>&- &
helper=$!
echo "$url" >&4

i=0
while ! grep -q '"event"' "$work/events" 2>/dev/null; do
  kill -0 "$helper" 2>/dev/null || fail "the helper exited without a message"
  i=$((i + 1))
  [ $i -lt 600 ] || fail "no message from the helper within 60 s"
  sleep 0.1
done
grep -q '"event":"ready"' "$work/events" || fail "the helper did not report ready"
echo "helper-check: $(head -n 1 "$work/events")"
if [ -n "$sandbox" ]; then
  grep -q "\"sandbox\":\"$sandbox\"" "$work/events" ||
    fail "the helper did not report sandbox $sandbox (REQ-CLI-019)"
  echo "helper-check: sandbox $sandbox"
fi

# The port, when a build opens it, is listening by the time the page
# loaded; wait a little longer anyway.
i=0
while ! listening && [ $i -lt 50 ]; do
  i=$((i + 1))
  sleep 0.1
done
case "$want" in
closed) listening && fail "the helper opened debugging port 9222 (REQ-CLI-022)" ;;
open) listening || fail "the window_test helper did not open debugging port 9222: the check cannot see a port" ;;
*) fail "want closed or open, not $want" ;;
esac
echo "helper-check: debugging port 9222 $want"

# Closing stdin closes the window and the helper exits with code 0.
exec 4>&-
i=0
while kill -0 "$helper" 2>/dev/null; do
  i=$((i + 1))
  [ $i -lt 100 ] || fail "the helper did not exit within 10 s of stdin closing"
  sleep 0.1
done
rc=0
wait "$helper" || rc=$?
[ $rc -eq 0 ] || fail "the helper exited with code $rc after stdin closed"
if grep -q '"event":"closed"' "$work/events"; then
  fail "the helper reported closed after stdin closed"
fi
grep -q '^nvn-window: crash' "$work/helper.err" && fail "the helper crashed"
echo "helper-check: the helper exits with code 0 when stdin closes"

if [ "$want" = open ]; then
  # Closing the window by itself, then stdin at once (REQ-CLI-020, 021).
  : >"$work/events"
  exec 4<>"$work/in"
  env -i PATH=/usr/bin:/bin DISPLAY="$DISPLAY" \
    HOME="$work/priv/home" TMPDIR="$work/priv/tmp" XDG_CONFIG_HOME="$work/priv/config" \
    XDG_CACHE_HOME="$work/priv/cache" XDG_DATA_HOME="$work/priv/data" \
    GIO_MODULE_DIR="$rt/gio-modules" GSETTINGS_BACKEND=memory FONTCONFIG_FILE="$rt/fonts/fonts.conf" \
    "$rt/nvn-window" "$work/priv" --close-after-load \
    <"$work/in" 3>"$work/events" >"$work/helper.err" 2>&1 4>&- &
  helper=$!
  echo "$url" >&4
  i=0
  while ! grep -q '"event":"closed"' "$work/events" 2>/dev/null; do
    kill -0 "$helper" 2>/dev/null || fail "the helper exited without reporting closed"
    i=$((i + 1))
    [ $i -lt 600 ] || fail "no closed message within 60 s with --close-after-load"
    sleep 0.05
  done
  exec 4>&-
  i=0
  while kill -0 "$helper" 2>/dev/null; do
    i=$((i + 1))
    [ $i -lt 100 ] || fail "the helper did not exit within 10 s after closed"
    sleep 0.1
  done
  rc=0
  wait "$helper" || rc=$?
  [ $rc -eq 0 ] || fail "the helper exited with code $rc after closed and stdin closing"
  grep -q '^nvn-window: crash' "$work/helper.err" && fail "the helper crashed"
  echo "helper-check: after closed, the helper exits with code 0 though stdin closes during shutdown"
fi

kill "$nvn_pid" 2>/dev/null || true
wait "$nvn_pid" 2>/dev/null || true
grep -q "$(echo "$url" | sed 's/.*t=//')" "$work/helper.err" "$work/priv/cef.log" 2>/dev/null &&
  fail "the session token is in the helper's error file"
echo "helper-check: done"
