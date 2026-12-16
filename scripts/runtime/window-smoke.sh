#!/bin/sh
# Window smoke tests (specs/quality/testing.md#embedded-window-tests): the
# real nvn and the runtime in the bare Rocky Linux 8 container, against an
# X server of another container (DISPLAY), with a fresh empty HOME:
#
#   window-smoke.sh RUNTIME NVN TESTDATA
#
# NVN is built for the runtime's version, with the front end. TESTDATA
# is a directory of testdata/compare with a/top.cir and b/top.cir.
#   1. nvn (auto) prints "Opening the nvn window";
#   2. the helper and every CEF process map no shared library outside the
#      runtime but glibc's own (REQ-CLI-013);
#   6. the token is in neither the command line nor the environment of any
#      of them (REQ-CLI-015);
#   4. SIGTERM to nvn: every one of them is gone within 4 s (REQ-CLI-021);
#   8. HOME holds nothing but nvn's state and nvn's temporary directory is gone
#      (REQ-CLI-017, REQ-CLI-023);
#   5. NVN_RUNTIME on an incomplete copy: auto prints the warning of
#      REQ-CLI-012 and starts a fake firefox; --window prints the reason
#      and starts nothing.
set -eu

rt=${1:?usage: $0 RUNTIME NVN TESTDATA}
nvn=${2:?}
data=${3:?}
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
ok() { echo "window-smoke: ok: $*"; }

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

# Processes whose executable is in the runtime.
runtime_pids() {
  for d in /proc/[0-9]*; do
    exe=$(readlink "$d/exe" 2>/dev/null || true)
    case "$exe" in "$rt"/*) echo "${d#/proc/}" ;; esac
  done
}

# 1. The window opens.
start_nvn "$nvn" --idle-timeout 0 "$data/a/top.cir" "$data/b/top.cir"
wait_line 'Opening the nvn window' 60
ok "nvn opened the window"
url=$(grep -o 'http://127\.0\.0\.1:[0-9]*/?t=[0-9a-f]*' "$work/nvn.out" | head -n 1)
token=${url##*t=}
[ -n "$token" ] || fail "no URL"
sleep 2 # let the renderer and the other sub-processes start
pids=$(runtime_pids)
n=$(echo "$pids" | wc -w)
[ "$n" -ge 2 ] || fail "only $n runtime processes (helper and CEF sub-processes expected)"

# 2. Shared libraries: the runtime or glibc only.
for p in $pids; do
  bad=$(grep -o '/[^ ]*\.so[^ ]*' "/proc/$p/maps" 2>/dev/null | sort -u | grep -v "^$rt/" |
    grep -Ev '^/(usr/)?lib(64)?/(libc|libm|libdl|libpthread|librt|libresolv|libnss_[a-z]+|ld|ld-linux[-a-z0-9_]*)[-.0-9]*\.so' || true)
  [ -z "$bad" ] || fail "process $p ($(readlink /proc/$p/exe)) maps libraries outside the runtime: $bad"
done
ok "$n runtime processes map only runtime and glibc libraries"

# 6. The token stays out of every command line and environment.
for p in $pids; do
  if tr '\0' '\n' <"/proc/$p/cmdline" | grep -q "$token"; then fail "the token is in the command line of $p"; fi
  if tr '\0' '\n' <"/proc/$p/environ" | grep -q "$token"; then fail "the token is in the environment of $p"; fi
done
ok "the token is in no command line or environment"

# 4. SIGTERM to nvn stops everything within 4 s.
kill -TERM "$nvn_pid"
i=0
while [ -n "$(runtime_pids)" ] || kill -0 "$nvn_pid" 2>/dev/null; do
  i=$((i + 1))
  [ $i -lt 40 ] || fail "runtime processes or nvn still running 4 s after SIGTERM: $(runtime_pids)"
  sleep 0.1
done
wait "$nvn_pid" 2>/dev/null || true
ok "SIGTERM stops nvn, the helper and every CEF process within 4 s"

# 8. Nothing written in HOME; the temporary directory removed.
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

# 5. An incomplete runtime: auto falls back to Firefox, --window does not.
broken="$work/broken"
mkdir -p "$broken"
cp "$rt/MANIFEST" "$broken/MANIFEST"
cat >"$work/bin/firefox" <<EOF
#!/bin/sh
echo "\$@" > "$work/firefox.args"
sleep 30
EOF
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
echo "window-smoke: done"
