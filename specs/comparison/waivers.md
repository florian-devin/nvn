# Waivers ("Mark as expected")

> Status: Implemented
> Related: [parameter diff](parameter-diff.md), [CLI batch mode](../cli/nvn-command.md#batch-mode-nvn-compare),
> [config](../config/presets-and-config.md)

A waiver records that a difference is expected, so it no longer counts as a
difference — in the UI summary and in the batch exit code.

## Waiver file

TOML ([ADR-0006](../adr/0006-toml-configuration.md)), meant to be committed
next to the design:

```toml
version = 1

[[waiver]]
id = "w-0001"
target = { kind = "device", a = "MN12", b = "XI3.M0" }
param = "w"                          # optional: only this parameter
expect = { a = "420n", b = "450n" }  # optional: only these values
reason = "Upsized in layout for matching"
created = 2026-11-26

[[waiver]]
id = "w-0002"
query = "model:rm1 status:b-only"    # waive every row matching this query
reason = "Metal resistors added by extraction"

[[waiver]]
id = "w-0003"
target = { kind = "cap", a = ["BL", "BLB"] }
reason = "Bitline coupling checked in signoff"

[[waiver]]
id = "w-0006"
target = { kind = "res", a = "VDD" }
reason = "Power grid re-routed on M5"
```

- `target` identifies one device pair (by A and/or B path), one cap pair (by A
  net names), the [total resistance](resistance.md#reporting) of one net
  (`res`, by A and/or B net name) or one net pair.
- `query` uses the [query language](../filtering/query-language.md) and can
  waive many rows.
- `param` limits the waiver to one parameter: other parameter differences on
  the same device still count.
- `expect` makes the waiver **value-locked**: if the values change, the waiver
  no longer applies.

### Settings targets

A [settings row](options-and-parameters.md#settings-row) is waived by a
target of kind `option` or `param` (netlist mode: a global parameter)
that names the setting on side A (`a`) or on side B (`b`), names
compared without case: `a` matches the A name of a row, `b` its B name
(the name of a B-only row, or the B name of a pair made by
`option_map`), and both together must both match. *Mark as expected*
writes `a`, or `b` for a B-only row:

```toml
[[waiver]]
id = "w-0006"
target = { kind = "option", a = "reltol" }
expect = { a = "1e-3", b = "1e-4" }
reason = "Extraction deck uses the signoff accuracy"
```

- `expect` is optional: when given, the waiver stays valid only while
  both effective values are the ones written (compared as in
  [REQ-CMP-101](options-and-parameters.md#comparing-values)); otherwise
  it covers any value of the setting.
- A [cumulative option](options-and-parameters.md#cumulative-options) has
  one row per definition: with `expect` the waiver covers the rows with
  these values, without it every row whose name on that side is the target's. A row found
  in B only has no A name: covering all the rows takes a second waiver
  with `b`.

### Library targets

In a [library comparison](model-libraries.md), `target` names a library
row by kind and key; `section` is optional and, when left out, the waiver
applies in every section:

```toml
[[waiver]]
id = "w-0004"
target = { kind = "model", name = "nch", range = { lmin = "1u", lmax = "5u", wmin = "100n", wmax = "10u" } }
param = "vth0"
reason = "Re-centred in v1.4 for every corner"

[[waiver]]
id = "w-0005"
target = { kind = "param", section = "ff", name = "dvth_n" }
expect = { a = "-0.03", b = "-0.035" }
reason = "Fast corner tightened"
```

- Kinds: `section`, `param`, `model` (a bin by `name` = family and
  `range` = the bounds the family uses, plus `ordinal` when several bins
  of one side have that range), `family`, `subckt`,
  `encrypted` (`name` = library path, `ordinal`), `ahdl` (`name` =
  library path) ([library path](model-libraries.md#encrypted-blocks-and-verilog-a)).
- The values of `range` are evaluated like card values and compared with
  the bin-pairing rule of
  [REQ-CMP-085](model-libraries.md#bins) (1e-9 relative); a bound of the
  family that `range` leaves out is taken as its default (0, or
  unbounded), so a waiver written before a family gained a dimension
  stops matching rather than matching several bins. L and W bounds may be
  written as on the card or as shown in the result: they match when equal
  as written, or after the `scalm` of either side's section, and an L or
  W upper bound of 1 m or more (after `scalm`) is unbounded, as in bin
  pairing.
- `param` and `expect` apply to `model` targets (one card parameter) and
  `expect` alone to `param` targets.
- Implementation notes (1.2 step 3, step 4): every library target kind
  is applied by `nvn compare --libraries`; `encrypted` and `ahdl` names
  are library paths, matched as written (case-sensitive), and an
  `encrypted` target without `ordinal` names block 1. Query waivers on
  library rows are rejected as not supported yet; a library target in a
  netlist comparison is invalid. A waiver whose `expect` fails on any row it
  matches (in any section) is stale and waives no row. Names match under
  the name-case rule the comparison used.

## Semantics

- **REQ-CMP-070** A waiver applies only while its target still exists and,
  when `expect` is given, the values are still the expected ones (within
  tolerance). Otherwise it is **stale**: it is listed in the waivers panel and
  the difference counts again.
- Waived rows get the status `waived` and keep their underlying status for
  filtering (`status:waived`, `waived:true`).

## UI

- *Mark as expected* (device detail panel) creates a value-locked waiver for
  the selected pair; for a parameter mismatch it targets the differing
  parameters. A reason is asked for (optional).
- **REQ-CMP-071** Waivers are saved immediately to the file given with
  `--waivers` (or chosen in the UI). Without one, the default is
  `~/.local/nvn/waivers/<A stem>-vs-<B stem>.toml` (stems of the first entry
  file of each side), created on the first *Mark as expected*. One file per
  comparison keeps waivers of one design from applying to another. The UI
  shows the file in use and allows choosing another one.
- A waivers panel lists waivers with their status (applied / stale /
  unused), and allows editing the reason or deleting.

## Implementation notes (M7)

- `internal/waiver` reads, edits and applies waiver files; stage 9 runs
  after classification, in `nvn compare` (`--waivers FILE`) and in every
  run and reclassification of a session.
- Every waiver needs an `id` (unique in the file) and either `target` or
  `query`. `param` and `expect` apply to device targets only, and
  `expect` needs `param`. Values may be written as text (`"420n"`) or
  numbers. Unknown keys are warnings, invalid values errors with
  `file:line`.
- A device target matches the rows whose A path and/or B path are the
  given ones (case-insensitive unless `name_case = sensitive`). A cap
  target names the two nets of a pair on A and/or B, in any order.
  **Net targets are read but not applied yet** (state `invalid`).
- A waiver without `param` covers the whole row, whatever its status.
  A `param` waiver covers that parameter of a `mismatch` or `conn` row;
  a row becomes `waived` only when every differing parameter of a
  `mismatch` is covered (connectivity is never waived by a parameter
  waiver). `expect` holds when both values are within the parameter's
  tolerance (`tolerance_per_param`, else `tolerance`, or
  `abs_tolerance_per_param`); an empty value means "absent".
- A `query` is a query of the Devices view, evaluated on the underlying
  statuses, and waives every matching row that is not identical.
- Waiver states: `applied` (covers at least one difference), `unused`
  (target found, nothing to cover), `stale` (target not found, or
  values no longer the expected ones; the message says which) and
  `invalid` (query that does not check, net target). A waived
  capacitance pair is no longer outside tolerance. The summary is
  recounted: waived rows are counted as `waived`, not as differences,
  and no longer make the topology differ.
- *Mark as expected* on a `mismatch` creates one value-locked waiver per
  differing parameter that has none yet (expected values written with a
  SPICE suffix when that reads back exactly); on other statuses, one
  waiver for the pair. Ids are `w-0001`, `w-0002`, … and `created` is
  the date. New waivers are appended to the file. A waiver's block runs
  from its `[[waiver]]` header to its last key line (comments above the
  next header belong to what follows); editing a reason replaces only
  the `reason` line (a comment at its end is kept; a reason written over
  several lines is refused), and deleting removes only the block, so
  comments and other keys are kept. The id `file` is reserved (it names
  the route that chooses the waiver file).
- Rows are found through indexes by device path and by net pair, built
  once per application in parallel over fixed shards, and query waivers
  are evaluated in parallel, so the cost grows with rows plus waivers.
- The waivers panel is a drawer opened from the run line of the results
  screen ("Waivers: N applied · M stale"); it shows the file in use
  (default or chosen), lets you use another file by absolute path or
  return to the default, and lists every waiver with its state, rows,
  message, an editable reason and *Delete* (confirmed inline). Edits
  re-apply the waivers to the kept results at once. An unreadable or
  invalid file is shown in the panel and not applied.
- The JSON result has `waivers_file`, `waivers` (id, status, rows,
  message, line) and, per device and capacitance row, `waived` and
  `waived_by`.
