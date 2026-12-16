#!/bin/bash
# Assembles the embedded window's runtime (specs/cli/embedded-window.md#the-window-runtime)
# from a CEF minimal distribution and the libraries of the Rocky Linux 8
# build container (scripts/runtime/builder.Dockerfile), where it runs.
#
# Usage: bundle.sh CEF_ARCHIVE OUTDIR VERSION ARCH WINRUNTIME
#   WINRUNTIME is the static tools/winruntime binary (writes the MANIFEST).
# Helpers already in OUTDIR (nvn-window, nvn-window-subprocess) are kept
# and get the same RUNPATH treatment.
set -euo pipefail

archive=${1:?usage: $0 CEF_ARCHIVE OUTDIR VERSION ARCH WINRUNTIME}
out=${2:?}
version=${3:?}
arch=${4:?}
winruntime=${5:?}

# glibc's own libraries, which the host provides (REQ-CLI-013).
host_lib() {
  case "$1" in
  libc.so.6 | libm.so.6 | libdl.so.2 | libpthread.so.0 | librt.so.1 | libresolv.so.2 | \
    ld-linux-x86-64.so.2 | ld-linux-aarch64.so.1 | linux-vdso.so.1 | linux-gate.so.1) return 0 ;;
  esac
  return 1
}

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
tar -C "$work" -xf "$archive"
dist=$(find "$work" -mindepth 1 -maxdepth 1 -type d -name 'cef_binary_*' | head -n 1)
[ -n "$dist" ] || { echo "bundle: no cef_binary_* directory in $archive" >&2; exit 1; }
cef_version=$(sed -n 's/^#define CEF_VERSION "\(.*\)"$/\1/p' "$dist/include/cef_version.h")
chromium_version=$(sed -n 's/^#define CHROME_VERSION_\(MAJOR\|MINOR\|BUILD\|PATCH\) \([0-9]*\)$/\2/p' "$dist/include/cef_version.h" | paste -sd.)
[ -n "$cef_version" ] && [ -n "$chromium_version" ] || { echo "bundle: cannot read the CEF version" >&2; exit 1; }

mkdir -p "$out/lib" "$out/locales" "$out/fonts" "$out/gio-modules"
echo "bundle: CEF Release/ and Resources/:" >&2
ls -l "$dist/Release" "$dist/Resources" >&2

# CEF itself: libraries and data, never the setuid chrome-sandbox.
for f in "$dist"/Release/*; do
  name=$(basename "$f")
  case "$name" in
  chrome-sandbox) continue ;;
  *.so | *.so.* | *.bin | *.json) cp "$f" "$out/$name" ;;
  esac
done
cp "$dist"/Resources/*.pak "$dist"/Resources/icudtl.dat "$out/"
cp "$dist/Resources/locales/en-US.pak" "$out/locales/en-US.pak"
# The minimal distribution is not stripped everywhere (libcef.so, and
# SwiftShader on arm64): strip what has a symbol table.
for f in "$out"/*.so "$out"/*.so.*; do
  [ -f "$f" ] || continue
  if readelf -S "$f" | grep -q '\.symtab'; then
    strip --strip-unneeded "$f"
  fi
done

# copy_lib PATH: a private copy, by its file name, of a host library.
copy_lib() {
  local src=$1 name
  name=$(basename "$src")
  if [ -e "$out/$name" ] || [ -e "$out/lib/$name" ]; then return 0; fi
  cp -L "$src" "$out/lib/$name"
  chmod 0644 "$out/lib/$name"
  echo "$name" >>"$work/copied"
}

# Libraries opened at run time with dlopen, which ldd does not list
# (REQ-CLI-013). libnssckbi.so is an alternatives link to p11-kit-trust.
libdir=/usr/lib64
for name in libsoftokn3.so libfreebl3.so libfreeblpriv3.so libnssckbi.so; do
  copy_lib "$libdir/$name"
done
for chk in libsoftokn3.chk libfreebl3.chk libfreeblpriv3.chk; do
  if [ -f "$libdir/$chk" ]; then cp "$libdir/$chk" "$out/lib/$chk"; fi
done
[ -e "$out/libvulkan.so.1" ] || copy_lib "$libdir/libvulkan.so.1"

# Every library linked by an ELF file of the runtime, recursively, found
# first in the runtime itself.
elf_files() {
  find "$out" -maxdepth 2 -type f | sort | while read -r f; do
    if [ "$(head -c 4 "$f" | od -An -c | tr -d ' ')" = '177ELF' ]; then echo "$f"; fi
  done
}
missing=""
while :; do
  before=$(find "$out/lib" -type f | wc -l)
  while read -r f; do
    while read -r line; do
      name=$(echo "$line" | awk '{print $1}')
      path=$(echo "$line" | awk '$2 == "=>" {print $3}')
      host_lib "$name" && continue
      case "$line" in
      *"not found"*) missing="$missing $name(for $(basename "$f"))" ;;
      *"=>"*) [[ "$path" == "$out"* ]] || copy_lib "$path" ;;
      esac
    done < <(LD_LIBRARY_PATH="$out:$out/lib" ldd "$f" 2>/dev/null | sed 's/^[[:space:]]*//' | grep -v '^/' || true)
  done < <(elf_files)
  after=$(find "$out/lib" -type f | wc -l)
  [ "$before" -eq "$after" ] && break
done
if [ -n "$missing" ]; then
  echo "bundle: libraries not found in the build container:$missing" >&2
  exit 1
fi

# RUNPATH (REQ-CLI-013): $ORIGIN:$ORIGIN/lib at the top level, $ORIGIN in lib/.
while read -r f; do
  case "$f" in
  "$out"/lib/*) rp='$ORIGIN' ;;
  *) rp='$ORIGIN:$ORIGIN/lib' ;;
  esac
  patchelf --set-rpath "$rp" "$f"
done < <(elf_files)

# Fallback fonts and their configuration (FONTCONFIG_FILE). The cache goes
# to $XDG_CACHE_HOME, which the helper's environment points to the private
# temporary directory (REQ-CLI-023).
for font in DejaVuSans.ttf DejaVuSans-Bold.ttf DejaVuSansMono.ttf DejaVuSansMono-Bold.ttf; do
  cp "$(find /usr/share/fonts -name "$font" | head -n 1)" "$out/fonts/$font"
done
cat >"$out/fonts/fonts.conf" <<'CONF'
<?xml version="1.0"?>
<!DOCTYPE fontconfig SYSTEM "urn:fontconfig:fonts.dtd">
<!-- Fonts of the nvn window: the fallback set next to this file, then the
     host's fonts when it has any. The cache lives in XDG_CACHE_HOME. -->
<fontconfig>
  <dir prefix="relative">.</dir>
  <dir>/usr/share/fonts</dir>
  <dir>/usr/local/share/fonts</dir>
  <cachedir prefix="xdg">fontconfig</cachedir>
  <alias><family>sans-serif</family><prefer><family>DejaVu Sans</family></prefer></alias>
  <alias><family>monospace</family><prefer><family>DejaVu Sans Mono</family></prefer></alias>
</fontconfig>
CONF

# Notices: CEF and Chromium, and for every bundled library its package,
# source RPM and licence, so that the exact sources can be named
# (ADR-0009, consequences).
notices="$out/THIRD_PARTY_NOTICES.md"
{
  echo "# Third-party notices of the nvn window runtime"
  echo
  echo "nvn $version, linux-$arch. CEF $cef_version, Chromium $chromium_version."
  echo
  echo "## Chromium Embedded Framework"
  echo
  echo "Binary distribution \`$(basename "$archive")\` of https://cef-builds.spotifycdn.com/,"
  echo "built from CEF $cef_version and Chromium $chromium_version. \`libcef.so\` contains"
  echo "Chromium and its third-party components, among them FFmpeg (LGPL-2.1),"
  echo "linked statically. Sources: https://bitbucket.org/chromiumembedded/cef"
  echo "and https://chromium.googlesource.com/chromium/src at the versions above."
  echo
  echo '```'
  cat "$dist/LICENSE.txt"
  echo '```'
  echo
  echo "## Libraries and fonts from Rocky Linux 8"
  echo
  echo "Shared libraries from these packages, replaceable by the user. They are"
  echo "unmodified except for their RUNPATH, set with patchelf (as are libcef.so"
  echo "and the other CEF libraries)."
  echo "Their sources are the source RPMs named here, kept available by the nvn"
  echo "project for three years after this release."
  echo
  echo "| File | Package | Source RPM | Licence |"
  echo "| --- | --- | --- | --- |"
  pkgs=""
  for f in $(cd "$out" && ls lib/* fonts/*.ttf | sort); do
    name=$(basename "$f")
    src=$(find /usr/lib64 /usr/share/fonts -name "$name" | head -n 1)
    real=$(readlink -f "$src")
    pkg=$(rpm -qf "$real" --qf '%{NAME}-%{VERSION}-%{RELEASE}.%{ARCH}\n' | head -n 1)
    srpm=$(rpm -qf "$real" --qf '%{SOURCERPM}\n' | head -n 1)
    lic=$(rpm -qf "$real" --qf '%{LICENSE}\n' | head -n 1)
    echo "| \`$f\` | $pkg | $srpm | $lic |"
    pkgs="$pkgs $(rpm -qf "$real" --qf '%{NAME}\n' | head -n 1)"
  done
  echo
  echo "## Licence texts"
  for p in $(echo "$pkgs" | tr ' ' '\n' | sort -u); do
    for l in /usr/share/licenses/"$p"/*; do
      [ -f "$l" ] || continue
      echo
      echo "### $p: $(basename "$l")"
      echo
      echo '```'
      cat "$l"
      echo '```'
    done
  done
} >"$notices"

# Build record: the CEF archive and every package of the build container.
{
  echo "cef_archive $(basename "$archive") $(sha256sum "$archive" | cut -d' ' -f1)"
  echo "build_image $(cat /etc/rocky-release)"
  rpm -qa --qf 'rpm %{NAME}-%{EPOCHNUM}:%{VERSION}-%{RELEASE}.%{ARCH}\n' | sort
} >"$out/BUILDINFO"

"$winruntime" manifest -dir "$out" -version "$version" -arch "$arch" -cef "$cef_version" -chromium "$chromium_version"
echo "bundle: $out: CEF $cef_version, Chromium $chromium_version, $(du -sh "$out" | cut -f1)" >&2
