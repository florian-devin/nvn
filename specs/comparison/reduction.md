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

- **REQ-CMP-030** In `fold` mode, every parasitic node MUST be attached to the
  net it belongs to and parasitic resistors (and inductors) removed. A node is
  resolved by the first strategy that applies:

  | Strategy | Applies to | How the net is found | Memory per element |
  | --- | --- | --- | --- |
  | `section` | Nodes declared in a DSPF `*\|NET` section | The section's net ([REQ-DIA-001](../parsing/dialects/dspf.md#net-sections)) | none |
  | `naming` | Nodes matching the sub-node pattern (DSPF delimiter, or `subnode_pattern`) whose base name is a known net | The base name (`BL:3`, `BL#3`, Magic `BL.n3` → `BL`) | none |
  | `network` | Any other node of a parasitic resistor | Union-find over the parasitic resistor network, after parsing | ≤ 64 bytes per node |

- A **named net** is a port, a global, a DSPF `*|NET`, the ground (`0`,
  the DSPF `*|GROUND_NET`), a node of a designed element whose name is
  neither a sub-node nor an instance-pin node (`XI0/MN12:D`, or any
  `name:pin` whose pin is not an index), or a node that has sub-nodes
  (`BL` when `BL:1` exists). A node that only parasitic elements use and
  that has no sub-nodes (`BLB_1` in `R_par_2194 (BLB BLB_1)`) is folded
  through the network.
- A `network` component takes the name of its named net (priority: DSPF
  `*|NET` → top port → global → shortest name); other names become aliases.
- **REQ-CMP-031** Folding MUST NOT merge two distinct named nets. A parasitic
  resistor whose ends resolve to two different named nets (`section`,
  `naming`), or whose union would join two components that each hold a
  different named net (`network`, processed in source order), is **not
  folded**: it is kept as a `res` device and `CMP-W-FOLD-MERGES-NETS` reports
  it — usually a designed resistor misclassified as parasitic.
- Folded resistors add their value to the total resistance of their net
  ([resistance per net](resistance.md), REQ-CMP-063).
- Parasitic capacitors are attached to the resolved nets. A capacitor whose
  two ends resolve to the same net is **intra-net**: it is dropped from the
  capacitance analysis and counted.
- The run summary reports how many element ends each strategy resolved
  (counting distinct nodes would mean remembering them); ends that are a
  named net themselves are not counted. `CMP-I-FOLD-NETWORK` reports the
  number of distinct `network` nodes and their memory, since a large count
  usually means `subnode_pattern` should be configured.
- `keep` mode turns parasitic resistors into ordinary devices (marked
  `parasitic`), and nodes are not folded: capacitors are aggregated per pair
  of nodes as written. It is meant for small inputs; the memory pre-check
  ([REQ-GEN-035](../architecture/parallelism-and-resources.md#memory-limit))
  warns when it would not fit.

## Streaming reduction

- **REQ-CMP-033** In `fold` mode, parasitic elements MUST be reduced while
  their chunk is parsed ([chunked parsing](../parsing/chunked-parsing.md)),
  never stored as objects:
  - resistors resolved by `section` or `naming` are only counted and
    their values summed per candidate ([resistance per net](resistance.md));
  - `network` resistors are recorded as compact node-ID pairs for the
    union-find that runs once parsing is complete;
  - capacitors at or above `min_cap` are added to the chunk's aggregates per
    net pair ([capacitance](capacitance.md)).
- A capacitor endpoint that cannot be resolved inside its chunk (for example
  an instance-pin node declared in a later DSPF section) is kept as a compact
  deferred record and resolved after all chunks are merged.
- Chunk aggregates are merged in chunk order with exact sums, so the result
  does not depend on the number of workers
  ([REQ-GEN-038](../architecture/parallelism-and-resources.md#how-work-is-parallelised)).
- Memory therefore depends on the number of nets and net pairs, not on the
  number of parasitic elements ([memory model](../architecture/performance.md#memory-model)).

### Implementation notes (M3)

- In a chunk, each node of a parasitic element is replaced by a
  **candidate** name: the base name of a sub-node (`net<delimiter>index` in
  DSPF files, then `subnode_pattern`), otherwise the node itself. Every run
  of elements keeps, for its parasitic elements: the candidates with their
  first location and how they appeared, the resistors and inductors whose
  two candidates differ (name, written nodes, value, location), and per
  candidate pair the exact capacitance sum, count and largest contributors.
  Resistors whose ends share a candidate are only counted (`same_net` in
  the aggregates). A capacitor
  whose value is an expression is kept as a deferred record and evaluated
  with the side's parameters.
- Folding runs once the side is read, per subcircuit body and in parallel
  over bodies: DSPF membership maps instance pins, ports and remembered
  sub-nodes to their net; resistor edges are processed in source order with
  a union-find whose components hold at most one named net; a component
  without a named net takes its shortest member name. Capacitor aggregates
  are then re-keyed to nets and merged; contributors are ordered by
  decreasing `|c × m|`, then source location.
- Designed element nodes are replaced by their nets; the IR keeps the nodes
  as written (`written_nodes`). Resistors kept by REQ-CMP-031 are added to
  the body as `res` (or `ind`) elements marked `parasitic`.
- The aggregates are in `Parasitics` of the subcircuit in the IR
  (`parasitics` in `nvn parse --json`).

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
    devices, otherwise they are not merged. The per-finger extraction
    parameters `nrd`, `nrs`, `sa`, `sb`, `sd` are not checked, whatever
    the comparison options: the merged device keeps one only when every
    merged device has the same value (within tolerance), and drops it
    otherwise.
- A single device with `m = k` is compared through its effective totals, so
  `MN_sa3 (m=2, w=0.8u)` on side A matches `MN41 + MN42` (0.76u each) on side B
  as `Σw 1.6u → 1.52u (2 merged)`.

## Reporting

The run summary lists, per side: folded nets and sub-nodes, dropped caps,
dropped shorted devices, and merges per kind. These counts appear in the run
header tooltip and in exports.

### Implementation notes (M4)

`internal/compare/reduce` applies steps 3 to 7 per side. Merges keep the
first device (in source order) and append the origins of the others.
Capacitors and resistors merge only when their values are numeric.
Series resistors merge per connected chain whose two end nets are the
nets used once in the chain; the internal nets are left without pins.
Parallel MOS devices are grouped by kind, model, `g`, `b`, the unordered
`{d, s}` pair and any other pin; within a group a device joins the first
cluster whose first device has every other parameter equal within
`tolerance` (a parameter present on one device only prevents the merge),
`nrd`, `nrs`, `sa`, `sb` and `sd` excepted. The merge does not depend on
`ignore_params` or `compare_params`, so reclassification keeps it valid.
The keys are computed in parallel over fixed shards.
