# Comparison pipeline

> Status: Draft
> Related: [architecture](../architecture/overview.md#engine-pipeline), [options](../config/presets-and-config.md#comparison-options)

A comparison takes two **elaborated** sides and a set of **options** and
produces a **result**. In library mode (`compare_mode = libraries`) the
stages are those of [model library comparison](model-libraries.md) instead.
Stages run in this order:

| # | Stage | Per side | Spec |
| --- | --- | --- | --- |
| 1 | Elaboration: top cell, parameters, black boxes | yes | [hierarchy](hierarchy.md#top-cell-selection), [values](../parsing/values-units-expressions.md) |
| 2 | Normalisation: names, globals, shorts, ground, parameter names and units | yes | [normalisation](normalization.md) |
| 3 | Hierarchy: flatten, or prepare per-subcircuit pairs | yes | [hierarchy](hierarchy.md) |
| 4 | Scope filters: exclude cells, devices, nets | yes | [filtering](../filtering/overview.md#scope-filters) |
| 5 | Reduction: folding, drops, merges | yes | [reduction](reduction.md) |
| 6 | Matching: pair nets and devices | joint | [matching](matching.md) |
| 7 | Diff: parameters, connections, statuses | joint | [parameter diff](parameter-diff.md) |
| 8 | Capacitance per net pair, resistance per net; simulator options and global parameters | joint | [capacitance](capacitance.md), [resistance](resistance.md), [options and parameters](options-and-parameters.md) |
| 9 | Waivers | joint | [waivers](waivers.md) |
| 10 | Result store: indexes, facets, summary | joint | [filtering](../filtering/overview.md), [HTTP API](../api/http-api.md) |

## Devices, parasitics and the matching graph

- **Designed devices** (everything not classified as parasitic) are matched
  and appear in the *Devices* view.
- **Parasitic resistors** are folded away by default, their values summed
  per net for the [resistance analysis](resistance.md); with
  `parasitic_resistors = "keep"` they become ordinary `res` devices.
- **Parasitic capacitors** never enter the matching graph. They contribute to
  the *Capacitance* view only.
- **Designed capacitors** are devices *and* contribute to the *Capacitance*
  view.
- Independent sources (`vsrc`, `isrc`) are excluded by default
  (`exclude_sources = true`) because they usually come from test benches.

## Determinism

- **REQ-CMP-001** For identical inputs and options, the result MUST be
  identical (same pairs, statuses, ordering and IDs), whatever the number of
  CPU cores. Parallel stages merge their outputs in a defined order and hash
  functions never depend on map iteration order.

## Re-evaluation without re-matching

Some options only change how stored differences are classified. Changing them
re-runs stages 7–10 on the stored matching (fast), not the full pipeline:

| Option | Re-runs |
| --- | --- |
| `tolerance`, per-parameter tolerances | 7–10 |
| `cap_tolerance`, `cap_abs_tolerance`, `res_tolerance`, `res_abs_tolerance` | 7–10 |
| `ignore_params`, `compare_params`, per-model ignores | 7–10 |
| `ignore_options`, `ignore_global_params` | 7–10 |
| waivers | 9–10 |
| capacitance view settings (unit, ground merge, only-outside-tolerance) | view only |

- **REQ-CMP-002** Changing tolerance or ignored parameters on the results
  screen MUST update statuses and counts without re-running matching.

Every other option change invalidates the result; the UI shows *Re-run* as the
primary action until the comparison is run again.

## Progress and cancellation

Each stage reports progress (`stage`, `done`, `total`) to the job
([architecture](../architecture/overview.md#concurrency-and-long-operations)).
Cancelling leaves the previous result untouched.

## Result summary

| Field | Meaning |
| --- | --- |
| `topology` | `matches` when there are no `a-only`, `b-only` or `conn` devices and every net is paired; otherwise `differs`. |
| `differences` | Number of unwaived device pairs whose status is not `identical`. |
| `devices` | Counts per status, matched count / total. |
| `capacitance` | Net pairs compared, outside tolerance, capacitor counts per side, total C per side. |
| `resistance` | Whether compared (and why not), nets compared, outside tolerance, resistor counts per side, total R per side ([resistance](resistance.md#reporting)). |
| `nets`, `subcircuits` | Counts per pairing method / status. |
| `settings` | Whether compared (and why not), and counts of settings rows per status, ignored included ([options and parameters](options-and-parameters.md#statuses)); never part of `topology` or `differences`, but counted by the exit code with `--fail-on any`. |
| `elapsed`, `options`, `inputs` | For the run header and exports. |

## Implementation notes (M4)

`internal/compare` runs stages 1–8 (`Run` for 1–6, `Classify` for 7–8
and the result). Scope filters (stage 4) run after normalisation since
M5, waivers (stage 9) since M7 ([waivers](waivers.md#implementation-notes-m7)). The result store (stage 10) is
`internal/session`: device rows in columns, the row order of every sort
key computed when a result is classified, and filtering and facet counts
over fixed shards in parallel. `Env.Progress` is called at the start of
every stage; an interactive comparison is cancelled at the next stage
boundary.
