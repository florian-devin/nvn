#!/bin/sh
# Builds and checks the embedded window's runtime for the architecture of
# this machine (REQ-CLI-013, REQ-CLI-014), with Docker:
#
#   scripts/runtime/build.sh VERSION [OUTDIR]     (default dist/runtime-<arch>)
#
# 1. fetch the CEF distribution of cef.lock (or use CEF_DIST) and check it;
# 2. build the helpers and bundle them with CEF and the Rocky Linux 8
#    libraries in the build container;
# 3. check the result in a bare Rocky Linux 8 container, also with a
#    negative case;
# 4. run the release helper (and a window_test one) there against an X
#    server of another container (helper-check.sh).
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
(cd "$root" && CGO_ENABLED=0 go build -trimpath -o "$tools/nvn" ./cmd/nvn)
goroot=$(cd "$root" && go env GOROOT)

rm -rf "$out"
mkdir -p "$out" "$tools/test-helper"
"$docker" build -t nvn-runtime-builder -f "$root/scripts/runtime/builder.Dockerfile" "$root/scripts/runtime"
# The helpers: the release one into the runtime, a window_test one aside.
for build in release test; do
  if [ $build = release ]; then dest=/out tags=""; else dest=/tools/test-helper tags=window_test; fi
  dbg=/tools/nvn-window-$build.debug
  "$docker" run --rm -e GOROOT=/goroot \
    -v "$goroot:/goroot:ro" -v "$root:/src:ro" -v "$(dirname "$archive"):/cef:ro" -v "$tools:/tools" -v "$out:/out" \
    nvn-runtime-builder /src/scripts/runtime/build-helper.sh "/cef/$(basename "$archive")" /src "$dest" "$tags" "$dbg"
done
"$docker" run --rm \
  -v "$root/scripts/runtime:/scripts:ro" -v "$(dirname "$archive"):/cef:ro" -v "$tools:/tools:ro" -v "$out:/out" \
  nvn-runtime-builder /scripts/bundle.sh "/cef/$(basename "$archive")" /out "$version" "$arch" /tools/winruntime
# Files created in the container belong to root: give them back.
"$docker" run --rm -v "$out:/out" -v "$tools:/tools" nvn-runtime-builder \
  chown -R "$(id -u):$(id -g)" /out /tools/test-helper /tools/nvn-window-release.debug /tools/nvn-window-test.debug

"$docker" run --rm --network none \
  -v "$root/scripts/runtime/check.sh:/check.sh:ro" -v "$tools:/tools:ro" -v "$out:/rt:ro" \
  "$bare" /check.sh /rt /tools/winruntime -version "$version" -arch "$arch" -helpers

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

# The helper in the bare container, with an X server in another one that
# shares only its socket directory and its shared memory (MIT-SHM). The
# release helper must not open a debugging port; a window_test helper in a
# copy of the runtime must, which proves the check sees one (REQ-CLI-022).
"$docker" build -t nvn-xvfb -f "$root/scripts/runtime/xvfb.Dockerfile" "$root/scripts/runtime"
xname=nvn-xvfb-$$
xvol=nvn-x11-$$
testrt=$(mktemp -d)
cleanup() {
  for c in ${smoke_containers:-}; do
    "$docker" rm -f "$c" >/dev/null 2>&1 || true
  done
  "$docker" rm -f "$xname" >/dev/null 2>&1 || true
  "$docker" volume rm "$xvol" >/dev/null 2>&1 || true
  rm -rf "$tools" "$testrt"
}
trap cleanup EXIT
"$docker" volume create "$xvol" >/dev/null
"$docker" run -d --name "$xname" --ipc shareable --shm-size 512m -v "$xvol:/tmp/.X11-unix" \
  nvn-xvfb sh -c 'chmod 1777 /tmp/.X11-unix && exec Xvfb :99 -screen 0 1600x1000x24 -nolisten tcp' >/dev/null
i=0
until "$docker" exec "$xname" test -S /tmp/.X11-unix/X99; do
  i=$((i + 1))
  [ $i -lt 100 ] || { "$docker" logs "$xname" >&2; echo "runtime: Xvfb did not start" >&2; exit 1; }
  sleep 0.1
done
cp -a "$out/." "$testrt/"
cp "$tools/test-helper/nvn-window" "$testrt/nvn-window"
# NVN_CHECK_SANDBOX=1 (CI, on a runner whose kernel allows unprivileged
# user namespaces) adds a run of the release helper in a container
# without Docker's seccomp and AppArmor profiles, which must report the
# namespace sandbox (REQ-CLI-019).
cases="$out:closed:release:: $testrt:open:test::"
if [ "${NVN_CHECK_SANDBOX:-0}" = 1 ]; then
  cases="$cases $out:closed:release:namespace:--security-opt=seccomp=unconfined,--security-opt=apparmor=unconfined"
fi
for case in $cases; do
  IFS=: read -r dir want build sandbox opts <<EOC
$case
EOC
  set -- "$dir" "$want" "$build" "$sandbox"
  # shellcheck disable=SC2086
  if ! "$docker" run --rm --network none --user "$(id -u):$(id -g)" --ipc "container:$xname" \
    $(echo "$opts" | tr ',' ' ') \
    -e DISPLAY=:99 -v "$xvol:/tmp/.X11-unix" \
    -v "$root/scripts/runtime/helper-check.sh:/helper-check.sh:ro" -v "$tools/nvn:/nvn:ro" -v "$1:/rt:ro" \
    "$bare" /helper-check.sh /rt /nvn "$2" "$4" 2>&1 | tee "$tools/helper-check.log"; then
    : # the exit status of the pipeline is tee's; checked below
  fi
  if ! grep -q '^helper-check: done' "$tools/helper-check.log"; then
    # Map the native addresses of a crash report to functions.
    addrs=$(sed -n 's/^nvn-window: crash: .* pc \(0x[0-9a-f]*\) ret \(.*\)$/\1 \2/p' "$tools/helper-check.log" | head -n 1)
    if [ -n "$addrs" ]; then
      echo "runtime: crash report of the $3 helper, mapped:" >&2
      "$docker" run --rm -v "$tools:/tools:ro" nvn-runtime-builder \
        sh -c 'addr2line -f -i -C -e "$0" "$@"; r=$(printf "%d" "$2");
          objdump -d -l --no-show-raw-insn --start-address=$((r - 96)) --stop-address=$((r + 16)) "$0" | tail -n 60' \
        "/tools/nvn-window-$3.debug" $addrs >&2 || true
    fi
    echo "runtime: the helper check failed ($3 helper)" >&2
    exit 1
  fi
done
# Window smoke tests: the real nvn, built for this runtime with the front
# end, in the layout of the full archive (bin/nvn, libexec/nvn/).
# NVN_WINDOW_SMOKE=1 (CI) makes them required.
if [ -f "$root/web/dist/index.html" ]; then
  (cd "$root" && CGO_ENABLED=0 go build -trimpath -ldflags "-X main.version=$version" -o "$tools/nvn-smoke" ./cmd/nvn)
  # smoke SANDBOX NETWORK [DOCKER-OPTIONS...]: one run, detached, driven
  # through a directory shared with the script (window-smoke.sh):
  # - with NETWORK "bridge", a packet capture in the container's network
  #   namespace (tcpdump in the X server's image) records every IP
  #   packet not to or from the loopback addresses, and must stay empty
  #   (ARP, ICMPv6 and MLD reports to ff02::16, which BPF's icmp6 misses
  #   behind their hop-by-hop header, are left out: the kernel sends them
  #   when the interface comes up)
  #   (REQ-CLI-017, REQ-GEN-008); then SYNC/go starts the run;
  # - SYNC/token: the processes are inspected as root from a privileged
  #   "docker exec" (the sandboxed ones are not dumpable);
  # - SYNC/close: Ctrl+Q is typed in the window through the X server.
  # props_check FILE: the xprop output of the nvn window.
  props_check() {
    ok=0
    grep -q '^WM_CLASS(STRING) = "nvn", "nvn"$' "$1" || { echo "runtime: window WM_CLASS is not nvn" >&2; ok=1; }
    grep -q '^_GTK_THEME_VARIANT(UTF8_STRING) = "dark"$' "$1" || { echo "runtime: window has no dark _GTK_THEME_VARIANT" >&2; ok=1; }
    # xprop draws the icons: "Icon (32 x 32):", the first one only kept.
    grep -Eq 'Icon \((32 x 32|128 x 128)\):' "$1" || { echo "runtime: window has no nvn icon (32 or 128 pixels)" >&2; ok=1; }
    if grep -q 'program specified maximum size' "$1"; then
      echo "runtime: window has a maximum size: it cannot be resized or maximised" >&2
      ok=1
    fi
    if [ $ok = 1 ]; then cat "$1" >&2; else echo "window-smoke: ok: window decoration (WM_CLASS nvn, dark variant, nvn icon, resizable)"; fi
    return $ok
  }
  props_failed=0
  smoke() {
    sandbox=$1
    network=$2
    shift 2
    sync="$tools/smoke-$sandbox"
    sname="nvn-smoke-$$-$sandbox"
    cname="nvn-capture-$$-$sandbox"
    smoke_containers="${smoke_containers:-} $sname $cname"
    mkdir -p "$sync"
    "$docker" run -d --name "$sname" --network "$network" --user "$(id -u):$(id -g)" --ipc "container:$xname" \
      "$@" -e DISPLAY=:99 -v "$xvol:/tmp/.X11-unix" -v "$sync:/sync" \
      -v "$root/scripts/runtime/window-smoke.sh:/window-smoke.sh:ro" \
      -v "$tools/nvn-smoke:/opt/nvn/bin/nvn:ro" -v "$out:/opt/nvn/libexec/nvn:ro" \
      -v "$root/testdata/compare/extra-device:/data:ro" \
      "$bare" /window-smoke.sh /opt/nvn/libexec/nvn /opt/nvn/bin/nvn /data "$sandbox" /sync >/dev/null
    if [ "$network" != none ]; then
      "$docker" run -d --name "$cname" --network "container:$sname" --cap-add NET_RAW --cap-add NET_ADMIN \
        -v "$sync:/sync" nvn-xvfb tcpdump -Z root -i any -nn -U -w /sync/net.pcap '(ip or ip6) and not icmp6 and not ip6 dst ff02::16 and not (host 127.0.0.1 or host ::1)' >/dev/null
      i=0
      until "$docker" logs "$cname" 2>&1 | grep -q 'listening on'; do
        i=$((i + 1))
        [ $i -lt 300 ] || { "$docker" logs "$cname" >&2; echo "runtime: tcpdump did not start" >&2; exit 1; }
        sleep 0.1
      done
    fi
    : >"$sync/go"
    inspected=0
    closed=0
    i=0
    while [ "$("$docker" inspect -f '{{.State.Running}}' "$sname")" = true ] && [ $i -lt 3000 ]; do
      i=$((i + 1))
      if [ $inspected = 0 ] && [ -s "$sync/token" ]; then
        inspected=1
        status=0
        "$docker" exec --privileged -u 0 "$sname" /window-smoke.sh inspect /opt/nvn/libexec/nvn \
          "$(cat "$sync/token")" "$sandbox" >"$sync/inspect.out" 2>&1 || status=$?
        echo "$status" >"$sync/inspected.tmp"
        mv "$sync/inspected.tmp" "$sync/inspected"
      fi
      if [ $closed = 0 ] && [ -e "$sync/close" ]; then
        closed=1
        # The window's decoration (specs/cli/embedded-window.md#window-behaviour):
        # WM_CLASS nvn, the dark variant, an icon of nvn's, and no maximum
        # size (a window of fixed size has its minimum as its maximum).
        "$docker" exec -e DISPLAY=:99 "$xname" sh -c \
          'id=$(xdotool search --onlyvisible --name . | head -n 1) && xprop -id "$id" WM_CLASS _GTK_THEME_VARIANT WM_NORMAL_HINTS && xprop -id "$id" _NET_WM_ICON | head -n 2' \
          >"$sync/props.out" 2>&1 || echo "runtime: xprop failed" >&2
        props_check "$sync/props.out" || props_failed=1
        "$docker" exec -e DISPLAY=:99 "$xname" sh -c \
          'id=$(xdotool search --onlyvisible --name . | head -n 1) && xdotool windowfocus "$id" && sleep 0.5 && xdotool key ctrl+q' ||
          echo "runtime: xdotool failed" >&2
      fi
      sleep 0.1
    done
    "$docker" wait "$sname" >/dev/null || true
    "$docker" logs "$sname" >"$tools/smoke-$sandbox.log" 2>&1 || true
    "$docker" rm -f "$sname" >/dev/null 2>&1 || true
    cat "$tools/smoke-$sandbox.log"
    if [ "$props_failed" = 1 ]; then
      echo "runtime: the window decoration check failed (sandbox $sandbox)" >&2
      exit 1
    fi
    if ! grep -q '^window-smoke: done' "$tools/smoke-$sandbox.log"; then
      echo "runtime: the window smoke tests failed (sandbox $sandbox)" >&2
      exit 1
    fi
    if [ "$network" != none ]; then
      "$docker" stop "$cname" >/dev/null
      "$docker" rm -f "$cname" >/dev/null
      packets=$("$docker" run --rm --network none -v "$sync:/sync:ro" nvn-xvfb tcpdump -nn -r /sync/net.pcap 2>/dev/null || true)
      if [ -n "$packets" ]; then
        echo "runtime: packets other than loopback during the window smoke tests:" >&2
        echo "$packets" | head -n 40 >&2
        exit 1
      fi
      echo "window-smoke: ok: no packet left the loopback addresses (capture on every interface of the container)"
    fi
  }
  smoke off bridge
  # NVN_CHECK_SANDBOX=1: again, where the renderer sandbox can run, with
  # the scenarios that depend on it (REQ-CLI-013, 015, 019, 021).
  if [ "${NVN_CHECK_SANDBOX:-0}" = 1 ]; then
    smoke namespace none --security-opt seccomp=unconfined --security-opt apparmor=unconfined
  fi
  # A copy of the window_test runtime for the end-to-end suite in the
  # real window (NVN_TEST_RUNTIME_OUT, CI).
  if [ -n "${NVN_TEST_RUNTIME_OUT:-}" ]; then
    mkdir -p "$NVN_TEST_RUNTIME_OUT"
    cp -a "$testrt/." "$NVN_TEST_RUNTIME_OUT/"
  fi
elif [ "${NVN_WINDOW_SMOKE:-0}" = 1 ]; then
  echo "runtime: the window smoke tests need the front end (make web)" >&2
  exit 1
else
  echo "runtime: window smoke tests skipped: no front end build (make web)"
fi
echo "runtime: $out"
