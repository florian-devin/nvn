# Reading the results

## Device statuses

| Status | Meaning |
| --- | --- |
| `identical` | Paired, same connections, parameters within tolerance. |
| `mismatch` | Paired, same connections, a parameter outside tolerance. |
| `conn` | Paired, but a pin is on a net that does not correspond. |
| `a-only` | Only on side A (missing on B). |
| `b-only` | Only on side B (extra on B). |
| `waived` | A difference covered by a waiver (*Mark as expected*). |

Select a row to open the detail panel: both sides' parameters with their
differences, the pins and nets, the source location of each side, how the
pair was made and, for an unpaired device, the closest candidate on the
other side.

## The query language

Every view has a query box (press `/` to focus it). Terms separated by
spaces must all match; `OR`, `NOT` (or `-`) and parentheses combine them.

| Intent | Query |
| --- | --- |
| Missing transistors | `status:a-only type:mos` |
| NMOS under `XI3` whose `w` changed by more than 5 % | `type:nmos path:XI3 delta.w>5%` |
| Models `nch_*` shorter than 50 nm | `model:nch_* l<50n` |
| Devices whose gate is on a word line | `pin.g:WL*` |
| Only `w` changed | `changed:w -changed:l,nf,m` |
| `w` between 1 µm and 2 µm on side B | `b.w:1u..2u` |
| Names by regular expression | `name~/^XI3\.M[0-9]+$/` |
| Capacitance of one pair | `pair:BL,BLB` |
| Bit-line pairs changed by more than 2 % | `net:BL* delta>2%` |
| Nets matched by vote | `method:vote` |

- `field:value` matches with wildcards (`*`, `?`), case-insensitively; a
  list `a,b,c` means any of them; `x..y` is a range.
- `<`, `<=`, `>`, `>=` compare numbers, which take SPICE suffixes (`420n`,
  `2fF`) and `%`.
- `~` matches a regular expression.
- Prefix a field with `a.` or `b.` to look at one side only.
- A bare word searches names, paths, models and nets.

The facets next to the table count rows per status, type and model and
stay in sync with the query. Saved filters (next to the query box) keep
queries you use often; *Settings* lists them.

## Capacitance

Each row is a net pair with its total capacitance on A and B, the number
of capacitors aggregated, and the difference. A pair is outside tolerance
when the difference exceeds both `cap_tolerance` (relative) and
`cap_abs_tolerance` (absolute, `0.01f` by default). The capacitance to a
net that the other side does not have (*unmatched*) is compared with 0.
Capacitors whose value uses an undefined parameter are compared by the
number in front of it: `3*number` against `5*number` shows
`3 × number`, `5 × number` and +67 %. They have rows of their own and are
not part of the totals in farads; `factor:number` lists them.
The detail panel lists the largest contributors (`top_contributors`, 16 by
default); *Show all* reads the side again to list every capacitor of the
pair. For a DSPF extraction, only the two nets' sections are read.

## Resistance per net

When both sides are extractions, the *Net mapping* tab also compares the
**total parasitic resistance** of every paired net: the sum of the
parasitic resistors folded into it (*Total R, A → B*). It is not a
point-to-point resistance, but it shows routing that became longer,
narrower or moved to another layer. A net is outside tolerance when the
difference exceeds both `res_tolerance` (relative, `tolerance` by default)
and `res_abs_tolerance` (absolute, `1` Ω by default). The *Total R outside*
card lists those nets (`routside:true`); other fields are `rtotal`
(`rtotal.b>1k`) and `rdelta`. When one side has no parasitic resistors (a
schematic), resistance is not compared.

## Simulator options and global parameters

nvn also compares the **settings** of the two netlists: the simulator
options (`.option reltol=1e-4 post`, `.temp`, Spectre `opts options …`)
and the top-level parameters (`.param`, Spectre `parameters`). Settings
are paired by name, without case, and compared with the parameter
tolerance; a flag (`post`) equals `post=1`. Option names are never
translated between simulators: `option_map = { runlvl = "errpreset" }`
pairs two names. A setting defined on one side only is a difference: nvn
does not know simulator defaults. Repeated `xa_cmd` options are compared
command by command, in deck order, with one row each.

Settings never change the topology verdict or the device differences,
but a differing setting makes `nvn compare` exit with 1. To accept it,
waive the row, list it in `ignore_options` or `ignore_global_params`
(globs; the *Schematic vs post-layout* preset ignores output options such
as `post` and `probe`), or set `compare_settings = false`. Parameters of
model library files (PDK corner sections) are compared only with
`compare_library_params = true`. In batch mode the summary prints a
`Settings` line, and `nvn query result.json settings` lists the rows
(fields: `nvn help fields settings`).

In the UI, the **Options** tab (key `5`) lists the settings rows in two
groups, simulator options then global parameters, each with its count of
differences; the tab count is the number of differing settings. Ignored
settings are struck through; *Show identical* lists every row. Selecting
a row shows every definition of each side, the effective one marked, with
links to the source view, and *Mark as expected* writes an `option` or
`param` waiver. The CSV export of this tab is `settings.csv`.

## Mark as expected (waivers)

*Mark as expected* on a difference writes a **waiver**: the row becomes
`waived`, and stays so in later runs while the values are unchanged. If a
netlist changes the waived value, the waiver becomes stale and the row is a
difference again. Waivers are stored in a TOML file (`--waivers FILE`, or a
default file per pair of inputs) that you can review and commit:

```toml
version = 1

[[waiver]]
id = "w-0001"
target = { kind = "device", a = "MN12", b = "XI3.M0" }
param = "w"
expect = { a = "420n", b = "450n" }
reason = "Upsized in layout for matching"

[[waiver]]
id = "w-0002"
query = "model:rm1 status:b-only"
reason = "Metal resistors added by extraction"

[[waiver]]
id = "w-0003"
target = { kind = "res", a = "VDD" }
reason = "Power grid re-routed on M5"
```

A `res` target covers the total resistance of one net (by its A and/or B
name); a `cap` target covers one net pair (`a = ["BL", "BLB"]`). An
`option` or `param` target covers one simulator option or global
parameter by its A name (B name for a setting only in B), with an
optional `expect`: `target = { kind = "option", a = "reltol" }`.

## Interchangeable devices and nets

When the names differ, parts of a circuit can be exact copies of each other:
the columns of a memory, parallel slices, the two halves of a symmetric
stage. nvn pairs them, but another pairing would be as good. It says so:
the summary has an *Ambiguous* line, the rows have an `interchangeable` badge,
and the detail panel gives the size of the group. A difference shown on such a
row is real, but it may belong to any member of the group.

`group>0 status:identical,mismatch,conn,a-only,b-only,waived` lists all these
devices, `group>0` the nets in *Net mapping*, and `group:3` one group.

To decide a group, give nvn one fixed point: port names
(`net_names = "ports"`), a net pair (`net_map`), or a device pair (below).

## Pairing devices by hand

When nvn leaves a device unpaired on each side but you know they are the
same device, or when it chose the wrong partner in a symmetric
structure, select the row and click *Pair with…* in the detail panel.
Pick the device of the other side (the list starts with the devices that
nobody paired; clear the query to search every device) and click *Pair
and re-run*. Matching then keeps that pair whatever its connections and
parameters, and compares it like any other pair: a manual pair whose
nets differ is still a connection mismatch.

Manual pairs show "Paired by hand" and the method *manual*
(`method:manual`). *Unpair* removes one. They are listed on the Load
screen with the other options, and are saved with *Save as preset*. In a
configuration file they are the `device_map` option:

```toml
[options]
device_map = [["MN12", "XI3.M0"]]
```

Write the paths as the Devices view shows them. An entry that names no
device, pairs devices of different kinds, or reuses a device of an
earlier entry is skipped with the warning `CMP-W-DEVICE-MAP`.

## Exports

*Export report* saves the result as:

- an **HTML report** that opens offline in any browser, with the summary,
  the differences and the options used;
- **CSV** tables of the current view (`settings.csv` for the settings);
- **JSON**, the full machine-readable result (its JSON Schema is
  `schema/nvn.result-1.json` in the release archive).

The same exports are available in [batch mode](batch.md).
