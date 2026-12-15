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

## Firefox does not open

nvn looks for `--browser CMD`, then `NVN_BROWSER`, then `firefox`,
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
