# Sourced by the runtime scripts: reads third_party/cef/cef.lock.
# lock_get KEY prints the value of KEY ("" when empty).
lock_file=${CEF_LOCK:-$(cd "$(dirname "$0")/../.." && pwd)/third_party/cef/cef.lock}
lock_get() {
  sed -n "s/^$1[[:space:]]*=[[:space:]]*\"\(.*\)\"[[:space:]]*$/\1/p" "$lock_file" | head -n 1
}
# cef_platform amd64|arm64 prints the CEF platform name.
cef_platform() {
  case "$1" in
  amd64) echo linux64 ;;
  arm64) echo linuxarm64 ;;
  *) echo "unknown architecture $1" >&2; return 1 ;;
  esac
}
