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
`cap_abs_tolerance` (absolute, `0.01f` by default).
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
name); a `cap` target covers one net pair (`a = ["BL", "BLB"]`).

## Exports

*Export report* saves the result as:

- an **HTML report** that opens offline in any browser, with the summary,
  the differences and the options used;
- **CSV** tables of the current view;
- **JSON**, the full machine-readable result (its JSON Schema is
  `schema/nvn.result-1.json` in the release archive).

The same exports are available in [batch mode](batch.md).
