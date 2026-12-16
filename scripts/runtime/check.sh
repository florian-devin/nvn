#!/bin/sh
# Runtime check (REQ-CLI-013, REQ-CLI-014, specs/quality/testing.md#embedded-window-tests).
# Runs inside a minimal Rocky Linux 8 container with no X11, GTK, NSS,
# fonts or browser, with the runtime and the static winruntime tool
# mounted. (The minimal image has GLib and libstdc++: the loader check
# below still refuses any library resolved outside the runtime.)
#
#   check.sh RUNTIME_DIR WINRUNTIME [winruntime check flags...]
#
# 1. winruntime check: MANIFEST, required files, RUNPATH, dependencies,
#    glibc symbol versions, no chrome-sandbox;
# 2. the dynamic loader of the container resolves every ELF file of the
#    runtime inside the runtime, glibc's own libraries excepted, with no
#    missing library or symbol version.
set -eu

rt=${1:?usage: $0 RUNTIME_DIR WINRUNTIME [flags]}
tool=${2:?}
shift 2

for lib in libX11.so.6 libnss3.so libfontconfig.so.1 libgtk-3.so.0; do
  for d in /usr/lib64 /lib64; do
    if [ -e "$d/$lib" ]; then
      echo "check: $d/$lib exists: this container is not bare enough for the check" >&2
      exit 1
    fi
  done
done

# CHECK_LOADER_ONLY=1 runs only the loader check (the negative test of CI).
if [ "${CHECK_LOADER_ONLY:-0}" != 1 ]; then
  "$tool" check -dir "$rt" "$@"
fi

loader=$(ls /lib64/ld-linux-x86-64.so.2 /lib/ld-linux-aarch64.so.1 2>/dev/null | head -n 1)
[ -n "$loader" ] || { echo "check: no dynamic loader found" >&2; exit 1; }
# The minimal image has no find: winruntime lists the ELF files.
elfs=$("$tool" elfs -dir "$rt")
fail=0
count=0
for f in $elfs; do
  count=$((count + 1))
  # LD_BIND_NOW and LD_WARN make the loader resolve every symbol, as
  # ldd -r does: a missing symbol or symbol version shows up too.
  out=$(LD_BIND_NOW=1 LD_WARN=1 "$loader" --list "$f" 2>&1) || {
    echo "FAIL $f: the loader cannot list it:" >&2
    echo "$out" >&2
    fail=1
    continue
  }
  bad=$(echo "$out" | grep -E 'not found|undefined symbol|=> /' | grep -v "=> $rt/" |
    grep -Ev '=> /(usr/)?lib(64)?/(libc|libm|libdl|libpthread|librt|libresolv)\.so\.[0-9]+ ' || true)
  if [ -n "$bad" ]; then
    echo "FAIL $f:" >&2
    echo "$bad" >&2
    fail=1
  fi
done
if [ "$count" -eq 0 ]; then
  echo "check: no ELF file checked in $rt" >&2
  exit 1
fi
[ "$fail" -eq 0 ] || exit 1
echo "check: the loader resolves all $count ELF files of $rt inside it"
