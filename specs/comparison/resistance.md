# Resistance per net

> Status: Implemented
> Related: [reduction](reduction.md#1-parasitic-folding), [capacitance](capacitance.md), [matching](matching.md),
> [Net mapping view](../ui/screens/net-mapping.md), [waivers](waivers.md)

Two extractions of the same design (a layout before and after a change, two
extraction decks, two extraction tools) differ mostly in their parasitics.
The [capacitance analysis](capacitance.md) answers "which net pairs gained or
lost capacitance?"; this analysis answers **"which nets gained or lost
parasitic resistance?"**, a proxy for routing that became longer, narrower or
moved to another layer.

## What is measured

The **total resistance** of a net, `ΣR`, is the sum of the values of the
parasitic resistors folded into it, with their count. It is not a
point-to-point resistance (driver to load): that would need each net's
resistor network to be kept, which the streaming reduction does not do
([ADR-0007](../adr/0007-streaming-parasitic-reduction.md)). A segment that
gets longer, a via that is removed, a net routed on another layer: all of
them change `ΣR`.

## Aggregation (per side)

- Inputs: the parasitic resistors that are folded
  ([REQ-CMP-030](reduction.md#1-parasitic-folding)) when
  `parasitic_resistors = "fold"`. Designed resistors are devices, compared in
  the Devices view, and are not counted. Parasitic resistors kept as devices
  because they join two named nets
  ([REQ-CMP-031](reduction.md#1-parasitic-folding)) are not counted either.
  Parasitic inductors are not counted.
- **REQ-CMP-063** In `fold` mode, every folded parasitic resistor MUST add
  its value to the total resistance `ΣR` of the net its two ends resolve to,
  and 1 to the net's resistor count. A resistor with a multiplier `m` adds
  `r / m`. A value that is an expression is evaluated with the side's
  parameters or, for each instance, with those of its cell, like a parasitic
  capacitor's; a value that cannot be evaluated
  is skipped with `EXPR-W-UNDEFINED`.
- The aggregation is streamed like the capacitance
  ([REQ-CMP-033](reduction.md#streaming-reduction)): a resistor whose two
  ends have the same candidate name in its chunk adds its value to that
  candidate's sum, and a resistor folded through the network carries its
  value in its compact edge record. Memory grows with the number of nets, not
  with the number of resistors.
- **REQ-CMP-064** Resistance sums MUST be exact like capacitance sums
  ([REQ-CMP-062](capacitance.md#exact-sums)): each value is rounded once to
  an integer number of 10⁻⁹ Ω and added to a 128-bit integer accumulator, so
  that sums do not depend on chunking, merge order or the number of workers.
- Hierarchy: the total of a flat net is the sum, over every instance path,
  of the totals of the cell-body nets that land on it, divided by the
  multiplier `m` of the instance. Nets that
  [normalisation](normalization.md) merges (shorts, ground aliases) add their
  totals.

## Comparison

- **REQ-CMP-065** Total resistances MUST be compared only when both sides
  have parasitic resistance, that is when each side folded at least one
  parasitic resistor with a value. Otherwise the analysis is reported as
  *not compared*, with the reason (`side A has no parasitic resistors`,
  `parasitic_resistors = keep`), and no net is outside tolerance: a schematic
  compared with an extraction never fails on resistance.
- A paired net is compared with its pair ([matching](matching.md)):
  `Δ = (ΣR_B − ΣR_A) / ΣR_A`; when `ΣR_A = 0`, `Δ` is the absolute value of
  `ΣR_B` with "(new)".
- A paired net is **outside tolerance** when
  `|ΣR_B − ΣR_A| > max(res_tolerance × max(ΣR_A, ΣR_B), res_abs_tolerance)`.
  `res_tolerance` defaults to the device `tolerance`; `res_abs_tolerance`
  defaults to `1` (1 Ω) so that short nets do not flood the result.
- An unpaired net is not compared: its difference is the net difference
  reported by the Net mapping view.
- Ground and supply nets are compared like any other net.

## Reporting

- Every net row carries `ΣR` and the resistor count of both sides, and, when
  the analysis is compared, whether the net is outside tolerance.
- The run summary has a `resistance` section: whether the analysis was
  compared (and why not), paired nets with resistance on at least one side,
  nets outside tolerance, resistor counts and total `ΣR` per side.
- With `--fail-on any`, nets outside resistance tolerance make the exit code
  1 ([batch mode](../cli/nvn-command.md#batch-mode-nvn-compare)); the
  topology verdict does not depend on them.
- A [waiver](waivers.md#waiver-file) with `target = { kind = "res", a = "BL" }`
  (A and/or B net name) covers a net outside tolerance.
- [Net mapping view](../ui/screens/net-mapping.md): *Total R, A → B* column,
  summary card and query fields `rtotal`, `rdelta`, `routside`
  ([query language](../filtering/query-language.md#fields--net-mapping-view)).
- Exports: `nets.csv` columns, and the HTML report's stat card and *Net
  resistance* section ([exports](../reports/exports.md)).

Changing `res_tolerance` or `res_abs_tolerance` re-runs stages 7–10 only
([re-evaluation](pipeline.md#re-evaluation-without-re-matching)).

## Example

Side A (`a.dspf`):

```dspf
*|DSPF 1.3
*|DIVIDER /
*|DELIMITER :
.SUBCKT top IN OUT
*|NET IN 1f
*|P (IN I 0)
*|S (IN:1)
R1 IN IN:1 10
R2 IN:1 IN:2 15
*|NET OUT 1f
*|P (OUT O 0)
R3 OUT OUT:1 20
.ENDS
```

Side B is the same file with `R2 IN:1 IN:2 40`: `ΣR(IN)` goes from 25 Ω to
50 Ω (+100 %, outside tolerance); `ΣR(OUT)` stays at 20 Ω.

## Out of scope

- Point-to-point resistance between the pins of a net (needs the resistor
  network of each net; a candidate after this analysis).
- The largest resistors of a net and a re-scan that lists them all, as the
  capacitance analysis has (REQ-CMP-061).
