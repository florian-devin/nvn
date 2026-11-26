#!/bin/sh
# Runs a command in a new network namespace that only has the loopback
# interface, so that any connection leaving 127.0.0.1 fails (REQ-GEN-008).
#
#   scripts/offline-run.sh npm --prefix web run e2e
#
# As root: plain unshare. Otherwise: an unprivileged user namespace
# (unshare --map-root-user), which needs kernel.unprivileged_userns_clone
# (and, on Ubuntu 24.04, kernel.apparmor_restrict_unprivileged_userns=0).
set -eu

if [ "$#" -eq 0 ]; then
  echo "usage: $0 COMMAND [ARG...]" >&2
  exit 2
fi

inner='
set -eu
if command -v ip >/dev/null 2>&1; then
  ip link set lo up
else
  python3 -c "
import fcntl, socket, struct
s = socket.socket()
fcntl.ioctl(s, 0x8914, struct.pack(\"16sH22x\", b\"lo\", 0x1 | 0x8 | 0x40))
"
fi
# Prove that the outside world is unreachable before running the command.
if command -v python3 >/dev/null 2>&1; then
  python3 -c "
import socket, sys
try:
    socket.create_connection((\"1.1.1.1\", 443), timeout=2)
except OSError:
    sys.exit(0)
sys.exit(\"offline-run: the network namespace can reach the internet\")
"
fi
exec "$@"
'

if [ "$(id -u)" -eq 0 ]; then
  exec unshare --net -- sh -c "$inner" sh "$@"
fi
exec unshare --map-root-user --net -- sh -c "$inner" sh "$@"
