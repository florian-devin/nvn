# Reduction

> Status: Draft
> Related: [pipeline](pipeline.md), [DSPF](../parsing/dialects/dspf.md), [capacitance](capacitance.md),
> [Load screen options](../ui/screens/load-and-configure.md#comparison-options)

Reductions remove differences that are electrically irrelevant before
matching. They run per side in the order below. Every merged or derived device
keeps the list of its origin elements, shown in the UI as "(2 merged)" and in
the source panel.

## 1. Parasitic folding

Option `parasitic_resistors = "fold"` (default) or `"keep"`.

- **REQ-CMP-030** In `fold` mode, nets connected through **parasitic**
  resistors (and parasitic inductors) MUST be merged into one net per
  connected component (union-find).
- The name of the merged net is chosen by priority: DSPF `*|NET` name → top
  port → global net → a name that is not a sub-node → the shortest name. All
  other names become aliases.
- **REQ-CMP-031** If one component contains two or more nets that are each a
  port, a global, or a DSPF `*|NET` of its own, folding merged distinct nets —
  usually a designed resistor misclassified as parasitic. Diagnostic
  `CMP-W-FOLD-MERGES-NETS` lists the nets and the resistor path between them.
- Parasitic capacitors are re-attached to the merged nets. A capacitor whose
  two ends fold into the same net is **intra-net**: it is dropped from the
  capacitance analysis and counted.

## 2. Small capacitors

- `min_cap` (default `0`, preset *Schematic vs post-layout*: `0.01f`): parasitic
  capacitors below this value are dropped before aggregation. Designed
  capacitors are never dropped by this rule.

## 3. Shorted devices

- `drop_shorted_devices` (default on): devices whose pins all connect to the
  same net after folding (typical layout dummies) are removed and counted in
  the summary. They are listed in the diagnostics drawer.

## 4. Merge capacitors per net pair

- `merge_caps` (default on): designed capacitors between the same two nets
  (orientation ignored) with the same model are merged into one device whose
  `c` is the sum of `c × m`.
- Parasitic capacitors are always aggregated per net pair in the
  [capacitance analysis](capacitance.md), independently of this option.

## 5. Merge series resistors

- `merge_series_r` (default off): a chain of designed resistors with the same
  model, joined by internal nets that touch exactly two resistor pins and
  nothing else (not a port, not global), becomes one resistor; `r` is summed.

## 6. Merge parallel resistors

- `merge_parallel_r` (default off): designed resistors with the same model
  between the same two nets become one resistor with
  `r = 1 / Σ(m / rᵢ)`.

## 7. Merge parallel MOS

- `merge_parallel_mos` (default on). Two or more MOS devices are parallel when
  they have the same kind and model, the same nets on `g` and `b`, the same
  unordered pair of nets on `{d, s}`, and the same `l` within tolerance.
- **REQ-CMP-032** Merging replaces them with one device where:
  - `w` = Σ `w_total` ([effective size](normalization.md#effective-mos-size)),
    `m` = 1;
  - `nf` = Σ `nf × m`;
  - `ad`, `as`, `pd`, `ps` are summed;
  - any other parameter must be equal (within tolerance) on all merged
    devices, otherwise they are not merged.
- A single device with `m = k` is compared through its effective totals, so
  `MN_sa3 (m=2, w=0.8u)` on side A matches `MN41 + MN42` (0.76u each) on side B
  as `Σw 1.6u → 1.52u (2 merged)`.

## Reporting

The run summary lists, per side: folded nets and sub-nodes, dropped caps,
dropped shorted devices, and merges per kind. These counts appear in the run
header tooltip and in exports.
