#!/bin/sh
# Window smoke tests (specs/quality/testing.md#embedded-window-tests): the
# real nvn and the runtime in the bare Rocky Linux 8 container, against an
# X server of another container (DISPLAY), with a fresh empty HOME:
#
#   window-smoke.sh RUNTIME NVN TESTDATA SANDBOX [SYNC]
#   window-smoke.sh inspect RUNTIME TOKEN SANDBOX
#
# NVN is built for the runtime's version, with the front end. TESTDATA
# is a directory of testdata/compare with a/top.cir and b/top.cir.
# SANDBOX is the renderer sandbox the run must report: off or namespace.
#   1. nvn -v (auto) prints "Opening the nvn window" and logs the expected
#      sandbox; with "off", it prints the note with the reason (REQ-CLI-019);
#   2. inspect: the helper and every CEF process, a renderer among them,
#      map no shared library outside the runtime but glibc's own
#      (REQ-CLI-013); with "namespace", the renderer is in another user
#      namespace than the helper, with "off" in the same one;
#   3. inspect: the token is in neither the command line nor the
#      environment of any of them (REQ-CLI-015);
#   4. SIGTERM to nvn: every one of them is gone within 4 s (REQ-CLI-021);
#   5. HOME holds nothing but nvn's state and nvn's temporary directory is
#      gone (REQ-CLI-017, REQ-CLI-023);
#   6. (sandbox off only) NVN_RUNTIME on an incomplete copy: auto prints
#      the warning of REQ-CLI-012 and starts a fake firefox; --window
#      prints the reason and starts nothing;
#   8. (sandbox off only) nvn --host ::1 opens the window, and
#      --host 127.0.0.2 falls back to the fake firefox without starting the
#      helper (the helper's resolver rule lets only the session's own
#      address through, REQ-CLI-017);
#   7. (with SYNC) the window opens again and the host closes it with
#      Ctrl+Q through the X server (SYNC/close): nvn prints "The nvn
#      window was closed." and exits with code 0, and no runtime process
#      is left (REQ-CLI-020).
#
# With SYNC, the run first waits for SYNC/go, so that the host can start
# a packet capture in the container's network namespace (REQ-CLI-017).
#
# Sandboxed processes are not dumpable, so a process of the same user
# cannot read their maps or environment: every read in inspect is fatal,
# and inspect runs as root with CAP_SYS_PTRACE. With SYNC (a directory
# shared with the host), the run writes the token to SYNC/token and waits
# for SYNC/inspected (the exit status of inspect; its output in
# SYNC/inspect.out): build.sh runs "docker exec --privileged -u 0 ...
# inspect". Without SYNC, the run inspects by itself (as root only).
set -eu

# Processes of the runtime: by executable (readable by root and for our
# own dumpable processes) or by the first word of the command line
# (readable for every process).
runtime_pids() { # runtime
  for d in /proc/[0-9]*; do
    exe=$(readlink "$d/exe" 2>/dev/null || true)
    arg0=$({ tr '\0' '\n' <"$d/cmdline" | head -n 1; } 2>/dev/null || true)
    case "$exe" in "$1"/*) echo "${d#/proc/}"; continue ;; esac
    case "$arg0" in "$1"/*) echo "${d#/proc/}" ;; esac
  done
}

if [ "${1:-}" = inspect ]; then
  rt=${2:?usage: $0 inspect RUNTIME TOKEN SANDBOX}
  token=${3:?}
  sandbox=${4:?}
  bad() {
    echo "window-smoke: inspect: FAIL: $*" >&2
    exit 1
  }
  pids=$(runtime_pids "$rt")
  n=0
  renderers=0
  helper_ns=
  renderer_ns=
  for p in $pids; do
    exe=$(readlink "/proc/$p/exe") || bad "cannot read the executable of $p"
    maps=$(cat "/proc/$p/maps") || bad "cannot read the maps of $p ($exe)"
    [ -n "$maps" ] || bad "empty maps for $p ($exe)"
    environ=$(tr '\0' '\n' <"/proc/$p/environ") || bad "cannot read the environment of $p ($exe)"
    cmdline=$(tr '\0' '\n' <"/proc/$p/cmdline") || bad "cannot read the command line of $p ($exe)"
    ns=$(readlink "/proc/$p/ns/user") || bad "cannot read the user namespace of $p ($exe)"
    # REQ-CLI-013: the runtime or glibc only.
    libs=$(echo "$maps" | grep -o '/[^ ]*\.so[^ ]*' | sort -u | grep -v "^$rt/" |
      grep -Ev '^/(usr/)?lib(64)?/(libc|libm|libdl|libpthread|librt|libresolv|libnss_[a-z]+|ld|ld-linux[-a-z0-9_]*)[-.0-9]*\.so' || true)
    [ -z "$libs" ] || bad "process $p ($exe) maps libraries outside the runtime: $libs"
    # REQ-CLI-015: no token.
    if echo "$cmdline" | grep -q "$token"; then bad "the token is in the command line of $p ($exe)"; fi
    if echo "$environ" | grep -q "$token"; then bad "the token is in the environment of $p ($exe)"; fi
    if [ "$exe" = "$rt/nvn-window" ]; then helper_ns=$ns; fi
    if echo "$cmdline" | grep -qE -- '(^| )--type=renderer( |$)'; then
      renderers=$((renderers + 1))
      renderer_ns=$ns
    fi
    n=$((n + 1))
  done
  [ -n "$helper_ns" ] || bad "no helper among the $n runtime processes"
  [ "$renderers" -ge 1 ] || bad "no renderer among the $n runtime processes"
  case "$sandbox" in
  namespace) [ "$renderer_ns" != "$helper_ns" ] || bad "sandbox namespace, but the renderer shares the helper's user namespace" ;;
  off) [ "$renderer_ns" = "$helper_ns" ] || bad "sandbox off, but the renderer is in another user namespace" ;;
  *) bad "unknown sandbox $sandbox" ;;
  esac
  echo "window-smoke: ok: $n runtime processes read ($renderers renderer): only runtime and glibc libraries, no token in command lines or environments, renderer user namespace as expected ($sandbox)"
  exit 0
fi

rt=${1:?usage: $0 RUNTIME NVN TESTDATA SANDBOX [SYNC]}
nvn=${2:?}
data=${3:?}
sandbox=${4:?}
sync=${5:-}
work=$(mktemp -d)
fail() {
  echo "window-smoke: FAIL: $*" >&2
  for f in "$work"/nvn.out "$work"/tmp/nvn-*/window.log; do
    [ -s "$f" ] || continue
    echo "--- $f" >&2
    tail -n 40 "$f" >&2
  done
  exit 1
}
ok() { echo "window-smoke: ok: $*  [$(date -u +%T)]"; }
# wait_file FILE SECONDS
wait_file() {
  i=0
  until [ -e "$1" ]; do
    i=$((i + 1))
    [ $i -lt $(($2 * 10)) ] || fail "no $1 within $2 s"
    sleep 0.1
  done
}

mkdir -p "$work/home" "$work/tmp" "$work/bin"
start_nvn() { # args...
  env -i PATH="$work/bin:/usr/bin:/bin" HOME="$work/home" TMPDIR="$work/tmp" DISPLAY="${DISPLAY:?}" \
    "$@" >"$work/nvn.out" 2>&1 &
  nvn_pid=$!
}
wait_line() { # pattern seconds
  i=0
  while ! grep -q "$1" "$work/nvn.out"; do
    kill -0 "$nvn_pid" 2>/dev/null || fail "nvn exited before printing: $1"
    i=$((i + 1))
    [ $i -lt $(($2 * 10)) ] || fail "nvn did not print within $2 s: $1"
    sleep 0.1
  done
}
# Chromium rewrites the command line of its sub-processes as one string,
# arguments separated by spaces: match a word, not a line.
has_renderer() {
  for p in $(runtime_pids "$rt"); do
    { tr '\0' '\n' <"/proc/$p/cmdline"; } 2>/dev/null || true
  done | grep -qE -- '(^| )--type=renderer( |$)'
}

if [ -n "$sync" ]; then
  wait_file "$sync/go" 120
fi

# 1. The window opens, with the expected sandbox.
start_nvn "$nvn" -v --idle-timeout 0 "$data/a/top.cir" "$data/b/top.cir"
wait_line 'Opening the nvn window' 60
grep -q "msg=window .*sandbox=$sandbox" "$work/nvn.out" || fail "nvn did not log sandbox=$sandbox"
if [ "$sandbox" = off ]; then
  grep -q "runs without Chromium's sandbox (.*)" "$work/nvn.out" || fail "no note for the sandbox off"
fi
ok "nvn opened the window (sandbox $sandbox)"
url=$(grep -o 'http://127\.0\.0\.1:[0-9]*/?t=[0-9a-f]*' "$work/nvn.out" | head -n 1)
token=${url##*t=}
[ -n "$token" ] || fail "no URL"

# 2, 3. Wait for a renderer, then inspect every runtime process.
i=0
until has_renderer; do
  i=$((i + 1))
  [ $i -lt 300 ] || fail "no renderer within 30 s"
  sleep 0.1
done
sleep 1 # let the other sub-processes start
if [ -n "$sync" ]; then
  echo "$token" >"$sync/token.tmp"
  mv "$sync/token.tmp" "$sync/token"
  wait_file "$sync/inspected" 120
  cat "$sync/inspect.out"
  [ "$(cat "$sync/inspected")" = 0 ] || fail "inspection failed"
else
  sh "$0" inspect "$rt" "$token" "$sandbox" || fail "inspection failed"
fi

# 4. SIGTERM to nvn stops everything within 4 s.
kill -TERM "$nvn_pid"
i=0
while [ -n "$(runtime_pids "$rt")" ] || kill -0 "$nvn_pid" 2>/dev/null; do
  i=$((i + 1))
  [ $i -lt 40 ] || fail "runtime processes or nvn still running 4 s after SIGTERM: $(runtime_pids "$rt")"
  sleep 0.1
done
wait "$nvn_pid" 2>/dev/null || true
ok "SIGTERM stops nvn, the helper and every CEF process within 4 s"

# 5. Nothing written in HOME; the temporary directory removed.
# nvn's own state (recent paths, REQ-CFG state file) is the only thing
# allowed: ~/.local/state/nvn/.
other=$(ls -A "$work/home" | grep -vx '.local' || true)
[ -z "$other" ] || fail "HOME has $other"
if [ -d "$work/home/.local" ]; then
  [ "$(ls -A "$work/home/.local")" = state ] && [ "$(ls -A "$work/home/.local/state")" = nvn ] ||
    fail "HOME/.local has more than nvn's state: $(ls -RA "$work/home/.local")"
fi
[ -z "$(ls -A "$work/tmp")" ] || fail "nvn left files in TMPDIR: $(ls -A "$work/tmp")"
ok "HOME has nothing but nvn's own state, and the temporary directory is gone"

# 7. Closing the window stops nvn.
if [ -n "$sync" ]; then
  start_nvn "$nvn" --idle-timeout 0 "$data/a/top.cir" "$data/b/top.cir"
  wait_line 'Opening the nvn window' 60
  i=0
  until has_renderer; do
    i=$((i + 1))
    [ $i -lt 300 ] || fail "no renderer within 30 s"
    sleep 0.1
  done
  sleep 1
  : >"$sync/close"
  i=0
  while kill -0 "$nvn_pid" 2>/dev/null; do
    i=$((i + 1))
    [ $i -lt 300 ] || fail "nvn still running 30 s after Ctrl+Q in the window"
    sleep 0.1
  done
  code=0
  wait "$nvn_pid" || code=$?
  [ "$code" = 0 ] || fail "nvn exited with code $code after the window closed"
  grep -q 'The nvn window was closed\.' "$work/nvn.out" || fail "no closed line"
  i=0
  while [ -n "$(runtime_pids "$rt")" ]; do
    i=$((i + 1))
    [ $i -lt 40 ] || fail "runtime processes left after the window closed: $(runtime_pids "$rt")"
    sleep 0.1
  done
  ok "Ctrl+Q in the window: nvn prints the closed line and exits with code 0, no runtime process left"
fi

if [ "$sandbox" != off ]; then
  echo "window-smoke: done"
  exit 0
fi

# 6. An incomplete runtime: auto falls back to Firefox, --window does not.
broken="$work/broken"
mkdir -p "$broken"
cp "$rt/MANIFEST" "$broken/MANIFEST"
printf '#!/bin/sh\necho "$@" > "%s/firefox.args"\nsleep 30\n' "$work" >"$work/bin/firefox"
chmod +x "$work/bin/firefox"
start_nvn env NVN_RUNTIME="$broken" "$nvn" --idle-timeout 0
wait_line 'Window unavailable: window runtime is incomplete: .*; opening Firefox\.' 20
i=0
until [ -s "$work/firefox.args" ]; do
  i=$((i + 1))
  [ $i -lt 50 ] || fail "the fake firefox was not started"
  sleep 0.1
done
kill -TERM "$nvn_pid"
wait "$nvn_pid" 2>/dev/null || true
ok "auto: an incomplete runtime falls back to Firefox"
rm -f "$work/firefox.args"
start_nvn env NVN_RUNTIME="$broken" "$nvn" --idle-timeout 0 --window
wait_line 'Use --no-window to open a browser instead' 20
grep -q 'The nvn window cannot open: window runtime is incomplete' "$work/nvn.out" || fail "--window: no reason"
sleep 1
[ ! -e "$work/firefox.args" ] || fail "--window started a browser"
kill -TERM "$nvn_pid"
wait "$nvn_pid" 2>/dev/null || true
ok "--window: the reason, the URL, and no browser"

# 8. The session's own address only: ::1 works, 127.0.0.2 falls back.
start_nvn "$nvn" --idle-timeout 0 --host ::1
wait_line 'Opening the nvn window' 60
grep -q 'http://\[::1\]:' "$work/nvn.out" || fail "--host ::1: no [::1] URL"
kill -TERM "$nvn_pid"
wait "$nvn_pid" 2>/dev/null || true
ok "--host ::1: the window opens"
rm -f "$work/firefox.args"
start_nvn "$nvn" --idle-timeout 0 --host 127.0.0.2
wait_line 'Window unavailable: the window opens only an nvn listening on 127.0.0.1 or ::1 (see --host); opening Firefox\.' 20
i=0
until [ -s "$work/firefox.args" ]; do
  i=$((i + 1))
  [ $i -lt 50 ] || fail "--host 127.0.0.2: the fake firefox was not started"
  sleep 0.1
done
[ -z "$(runtime_pids "$rt")" ] || fail "--host 127.0.0.2: the helper was started"
kill -TERM "$nvn_pid"
wait "$nvn_pid" 2>/dev/null || true
ok "--host 127.0.0.2: falls back to Firefox, no helper"
echo "window-smoke: done"
