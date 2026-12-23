# Capacitance per net pair

> Status: Draft
> Related: [reduction](reduction.md), [matching](matching.md), [Capacitance view](../ui/screens/capacitance.md)

Post-layout comparisons care less about individual parasitic capacitors than
about the **total capacitance between two nets**. This analysis answers "which
net pairs gained or lost capacitance?".

## Aggregation (per side)

- Inputs: all capacitors — designed and parasitic — after
  [folding](reduction.md#1-parasitic-folding).
- **REQ-CMP-060** For every unordered pair of distinct nets `{n1, n2}`, nvn
  MUST compute `ΣC = Σ c × m` over the capacitors between them and their count.
  Orientation is ignored (`BL–BLB` ≡ `BLB–BL`).
  - An instance with `m = k` stands for `k` copies of its cell: the
    capacitors of the cell count `k` times.
  - The `c` and `m` of a parasitic capacitor may depend on the parameters
    of its cell. They are then evaluated for each instance, during
    elaboration (REQ-PAR-022); such capacitors are kept one by one in the
    parsed netlist, not aggregated.
- Capacitors to a ground net give the pair `{net, ground}`.
- Aggregation is streamed during parsing for parasitic capacitors
  ([streaming reduction](reduction.md#streaming-reduction)); designed
  capacitors are added during the comparison.
- **REQ-CMP-061** Each pair keeps its exact sum, its count, and its
  `top_contributors` largest capacitors (default 16) with their source
  location. The full list is not kept: *show all* starts a re-scan job that
  reads only the two nets' DSPF sections (byte ranges are recorded) or, for
  other formats, scans the side's parasitic files in parallel, with progress
  and cancellation.

### Exact sums

- **REQ-CMP-062** Capacitance sums MUST be accumulated in fixed point: each
  value is rounded once to an integer number of 10⁻²⁴ F and added to a 128-bit
  integer accumulator. Integer addition is associative, so sums are identical
  whatever the chunking, the merge order or the number of workers. Sums are
  converted to floating point only for comparison and display.

### Values that cannot be evaluated

- **REQ-CMP-066** A capacitor whose `c × m` depends on an undefined name
  MUST NOT be left out. Its value is split into a number and a **factor**,
  the part that cannot be evaluated: `3*number` is 3 × `number`. The
  capacitors of a net pair are summed per factor, and the sums with the
  same factor on both sides are compared by their numbers only:
  `3*number` against `5*number` is 3 → 5, +66.7 %, whatever `number` is.
  - The factor is a canonical text: names without case, products and sums
    in a fixed order, numbers taken out (`number*3p`, `3p*number` and
    `1p*number + 2p*number` are all 3p × `number`; `2*n+4` is 2 × `(2+n)`).
  - Factors whose numbers are equal within `cap_tolerance`
    (`3+number`, `3.003+number`) are the same factor across sides.
  - Each factor of a net pair is a row of its own, after the rows in
    farads. Numbers and different factors are never added together: a pair
    with `1p` on A and `5*number` on B has a removed row and a new row.
  - `cap_tolerance` applies; `cap_abs_tolerance`, in farads, does not.
  - The totals (total C, total per net) hold only values in farads; the
    counts of capacitors and pairs include every row.
  - A capacitor with a numeric `c` and an `m` that cannot be evaluated is a
    multiple of `m`.

## Cross-side pairing

- An A pair `{a1, a2}` corresponds to the B pair `{pair(a1), pair(a2)}` using
  the net pairs from [matching](matching.md).
- A pair whose nets are paired but which has capacitors on one side only is
  compared with `ΣC = 0` on the other side (shown as "new" or "removed").
- **REQ-CMP-067** A pair involving an unpaired net MUST be compared with
  `ΣC = 0` on the other side, like any other pair, and be outside tolerance
  accordingly: capacitance that one side alone has is a difference. It is
  listed with the net marked *unmatched*.
- Nets that **only capacitors reach**, such as floating fill shapes, take no
  part in matching, which follows devices. They are paired here, for this
  analysis only, by their capacitance to nets already paired:
  1. nets with exactly the same capacitance to the same neighbours, up to
     four capacitors away, those with equal names first; the neighbours
     that go with a pair are paired with it;
  2. then the nets whose capacitance is the closest, with at most half of
     it different: the clear choices first, since they tell the nets around
     them apart, then the others. Each net is compared with a bounded
     number of candidates.

  A port is only paired with a port, and ground and global nets never in
  this way. Nets with other names thus give no difference by themselves.

## Small net pairs

- **REQ-CMP-035** `min_cap` (default `0`, preset *Schematic vs post-layout*:
  `0.01f`) applies to the **sum** of a net pair: a pair whose `ΣC` is below
  it on both sides is not listed and is no difference. Capacitors are never
  dropped one by one, since many small ones add up. The totals (per side,
  per net) keep every capacitor. The side summary counts the capacitors of
  the pairs left out (`caps_below_min_cap`). Pairs with a
  [factor](#values-that-cannot-be-evaluated) are always listed.

## Comparison

- `Δ = (ΣB − ΣA) / ΣA`; when `ΣA = 0`, `Δ` is the absolute value with "(new)".
- A pair is **outside tolerance** when `|ΣB − ΣA| > max(cap_tolerance ×
  max(ΣA, ΣB), cap_abs_tolerance)`. `cap_tolerance` defaults to the device
  `tolerance`; `cap_abs_tolerance` defaults to `0.01f` so that tiny pairs do
  not flood the result.

## View-level settings

These change the presentation only and never re-run the comparison:

| Setting | Effect |
| --- | --- |
| Filter nets | [Query](../filtering/query-language.md) over net names and values, e.g. `BL*` or `net:BL* delta>2%`. |
| Only outside tolerance | Hide pairs within tolerance (default on). |
| Treat `0` / `VSS` / `gnd!` as one | Sum all pairs to any ground-like net (`cap_ground_names`, default `0 gnd gnd! vss vss!`) into a single `{net, GND}` pair. |
| Unit | `aF`, `fF` (default), `pF`. |
| Sort | By `\|Δ\|` (default), ΣA, ΣB, net name. |

## Summary

| Card | Value |
| --- | --- |
| Net pairs compared | Number of pairs present on at least one side. |
| Caps merged (A / B) | Number of capacitors aggregated per side. |
| Outside ±tolerance | Number of pairs outside tolerance. |
| Total C, A → B | Sum of all pairs per side, in the selected unit. |

## Per-net totals

The total capacitance of each net (sum of all its pairs, including ground) is
computed for both sides and shown in the *Net mapping* view.

## Implementation notes (M4)

- Each side's pairs are its parasitic aggregates (re-keyed to the flat
  nets during elaboration and normalisation) plus its designed capacitors
  after reduction (`c × m`, one contributor per device). Rows are listed
  in the order of side A's net pairs, then the pairs found on side B only.
- `new` marks a pair with `ΣA = 0`, `removed` a paired pair with `ΣB = 0`;
  `ground` marks a pair with a ground net. With `--fail-on any`, pairs
  outside tolerance make the exit code 1; a schematic compared with an
  extraction therefore fails on capacitance unless `--fail-on topology`
  is used. The view-level settings come with the Capacitance view (M6):
  ground merging sums, per side, every pair whose one net is in
  `cap_ground_names` (case-insensitive) into `{net, GND}`, with exact
  sums, the counts added and the largest contributors kept; a pair between
  two ground-like nets is left as it is.

## Implementation notes (M6): re-scan

Parasitic capacitors are aggregated by candidate node names while a chunk
is parsed, and candidates are resolved to nets only once the whole side is
read ([streaming reduction](reduction.md#streaming-reduction)), so the
re-scan job (`POST /runs/{run}/caps/{pair}/rescan?side=`) works in three
steps, with memory bounded by the pair's capacitors:

1. *Locating*: the stored netlist is elaborated again (no file is read)
   with a hook that notes which parasitic pairs of which cell bodies land
   on the pair's flat nets (their keys and aliases), under which instance
   paths. In per-subcircuit mode only the pair's cell is elaborated.
2. *Pass 1*: the side is read with a probe on those cells' nets; the fold
   lists every candidate name that resolves to them.
3. *Pass 2*: the side is read again, keeping every capacitor whose two
   candidates are in that list; the fold resolves them to net pairs, and
   the capacitors of the located pairs are listed under each instance
   path. Designed capacitors come from the elaborated design.

Both passes read the files in parallel chunks like a load, with progress
per pass and cancellation. The job refuses to run when a file changed
since the comparison. The list is complete when it holds as many
capacitors as the comparison aggregated for the pair; for a pair to the
merged ground of the view, every underlying pair is scanned.

On a side whose `*|NET` sections are all in one plain (not gzip) DSPF
file, and in flatten mode, the passes read only an excerpt: the file
header (up to the first section) and the sections of the pair's nets,
located from the section lines recorded at load time and the file's line
checkpoints, copied into a private temporary file that is removed
afterwards. Every capacitor of a pair is written in the section of one of
its nets, and sub-nodes are resolved by their net's section, so the
excerpt holds them all; locations are mapped back to the side's file. If
the excerpt does not give as many capacitors as the comparison
aggregated, the full two passes run instead.
