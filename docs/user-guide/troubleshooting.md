# Troubleshooting

## No display

When neither `DISPLAY` nor `WAYLAND_DISPLAY` is set (an SSH session without
X forwarding, a batch job), nvn does not start a browser. It prints:

```
No display found. From your desktop, run:
  ssh -L 8765:127.0.0.1:43127 <this-host>
then open http://localhost:8765/?t=3f9c…
```

Run the `ssh -L` command on your desktop and open the link there.

## The nvn window does not open

nvn prints the reason, for example `Window unavailable: no window runtime
next to nvn (…); opening Firefox.` Common causes:

- **No runtime**: only `nvn` was copied. Install the full archive, keeping
  `bin/` and `libexec/` together, or point `NVN_RUNTIME` to the
  `libexec/nvn` directory.
- **`window runtime 1.4.0 does not match nvn 1.4.1`**: the runtime comes
  from another release. Use the runtime of the same archive.
- **`window runtime is incomplete: <file>`**: a copy was interrupted.
  Unpack the archive again.
- **`the window did not open within 15 s`**: the runtime is on a slow
  file system. Set `NVN_WINDOW_TIMEOUT=60s` (or `window_timeout` in the
  config).
- **`cannot open display`**: the display in `DISPLAY` is not reachable
  (an expired X forwarding, a VNC session that ended).

The helper's own messages are in `window.log` in nvn's temporary directory
while nvn runs (`-v` also logs the engine version and the sandbox mode).
If the window closes unexpectedly, nvn prints the last lines of that log
with its warning, because the file is removed when nvn exits.

## The window runs without Chromium's sandbox

nvn prints `Note: the nvn window runs without Chromium's sandbox
(<reason>)`. Chromium's sandbox needs unprivileged user namespaces, and
the reason says what stopped them:

- **`user namespaces disabled`**: the host sets
  `user.max_user_namespaces = 0` (or
  `kernel.unprivileged_userns_clone = 0`).
- **`user namespaces restricted by AppArmor`**: Ubuntu 24.04 and later
  (`kernel.apparmor_restrict_unprivileged_userns = 1`).
- **`user namespaces unavailable`**: no sysctl forbids them, but a
  process cannot create one, as in a container with a seccomp profile.

The window still works: it only ever loads nvn's own pages from
`127.0.0.1`. To get the sandbox, ask the host's administrators about the
setting above.

## Firefox does not open

When the nvn window is not used, nvn looks for `--browser CMD`, then `NVN_BROWSER`, then `firefox`,
`firefox-esr` and `xdg-open`. If Firefox reports that it is already running
or that its profile is locked (a home directory shared over NFS with
another host), use a profile of its own:

```bash
nvn --browser "firefox --no-remote -P nvn %u" A B
```

`%u` is replaced by the link. You can always open the printed link in a
browser yourself.

## An include is not found

The Load screen and `nvn parse --tree` show the include tree with the
paths that were tried. Add the directory with `-I DIR` (or in the
interface), or set `NVN_INCLUDE_PATH`, or check that the environment
variables used in the path (`$PDK_ROOT`) are set.

## The dialect is wrong

`nvn parse FILE` prints the detected dialect and the detection scores of
each file. Force the dialect with `--dialect-a D` / `--dialect-b D` or
`[netlist.a] dialect = "..."`.

## Many devices are unmatched

- Check the top cells (`--top-a`, `--top-b`): the summary shows which cell
  was chosen on each side and why.
- Port names that differ between the sides need `net_map`.
- Renamed models need `model_map`, or `match_model = false`.
- In an extraction, a node that nvn cannot attribute to a net is folded
  through the resistor network; if sub-nodes follow an unusual naming
  scheme, set `netlist.subnode_pattern`.
- The closest candidate in the detail panel of an unpaired device shows
  which pins differ. When you know two devices are the same, pair them
  with *Pair with…* ([pairing by hand](results.md#pairing-devices-by-hand)).

## Reporting a problem

Run `nvn parse --json ir.json` on the netlist and `nvn compare --json
result.json` with the same options; `nvn version` gives the version.
Proprietary netlists should not be shared: a small netlist that shows the
same problem is the best report.
