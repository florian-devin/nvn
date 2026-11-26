# Waivers ("Mark as expected")

> Status: Draft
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
```

- `target` identifies one device pair (by A and/or B path), one cap pair (by A
  net names) or one net pair.
- `query` uses the [query language](../filtering/query-language.md) and can
  waive many rows.
- `param` limits the waiver to one parameter: other parameter differences on
  the same device still count.
- `expect` makes the waiver **value-locked**: if the values change, the waiver
  no longer applies.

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
