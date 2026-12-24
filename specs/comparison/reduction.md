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
  - capacitors are added to the chunk's aggregates per net pair
    ([capacitance](capacitance.md)).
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
  with the side's parameters; one that depends on the parameters of its
  cell is evaluated at elaboration, for each instance (`exprs` in the IR).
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

- `min_cap` does not drop capacitors: it leaves small net pairs out of the
  [capacitance analysis](capacitance.md#small-net-pairs) (REQ-CMP-035).
  Up to 1.6 it dropped parasitic capacitors one by one while parsing, which
  hid the sum of many small ones.
- In `nvn parse`, `netlist.min_cap` leaves out the net pairs of a cell whose
  sum is below it.

## 3. Shorted devices

- `drop_shorted_devices` (default on): devices whose pins all connect to the
  same net after folding (typical layout dummies) are removed and counted in
  the summary. They are listed in the diagnostics drawer. The substrate net
  of a resistor, capacitor, inductor or diode does not count.
- **REQ-CMP-036** In per-subcircuit modes, an instance whose ports are all on
  one net MUST NOT be dropped when its cell holds more than its ports show:
  a device on an internal or global net, or one that this rule never drops,
  in the cell or in the cells below it. A black box without a definition or
  with an empty one is a device like any other.

## 4. Merge capacitors per net pair

- `merge_caps` (default on): designed capacitors between the same two nets
  (orientation ignored) with the same model are merged into one device whose
  `c` is the sum of `c × m`. Values that cannot be evaluated merge when
  they have the same [factor](capacitance.md#values-that-cannot-be-evaluated)
  (REQ-CMP-066): `3*number` and `1*number` in parallel become `4*number`.
  Capacitors with different factors stay separate devices.
- A designed capacitor that has nothing to merge with is rewritten too:
  `c × m`, then `m = 1`. One with `m = 2` is thus equal to the two
  capacitors that the other side writes.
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
- With `merge_series_r` or `merge_parallel_r` on, a resistor alone is
  rewritten to `r / m`, then `m = 1`.

## 7. Merge parallel MOS

- `merge_parallel_mos` (default on). Two or more MOS devices are parallel when
  they have the same kind and model, the same nets on `g` and `b`, the same
  unordered pair of nets on `{d, s}`, and the same `l` within tolerance.
- **REQ-CMP-032** Merging replaces them with one device where:
  - `w` = Σ `w_total` ([effective size](normalization.md#effective-mos-size)),
    `m` = 1;
  - `nf` = Σ `nf × m`;
  - `ad`, `as`, `pd`, `ps` are summed per net: the merged device has the
    `d` and `s` nets of the first one, and a finger drawn the other way
    round (its `d` on the `s` net) adds its `as` to `ad`, its `ps` to `pd`
    and the reverse. Its `nrd` and `nrs` are exchanged likewise;
  - any other parameter must be equal (within tolerance) on all merged
    devices, otherwise they are not merged. The per-finger extraction
    parameters `nrd`, `nrs`, `sa`, `sb`, `sd` are not checked, whatever
    the comparison options: the merged device keeps one only when every
    merged device has the same value (within tolerance), and drops it
    otherwise.
- A single device with `m = k` is compared through its effective totals, so
  `MN_sa3 (m=2, w=0.8u)` on side A matches `MN41 + MN42` (0.76u each) on side B
  as `Σw 1.6u → 1.52u (2 merged)`.

## 8. Merge series MOS stacks

- `merge_series_mos` (default off; no built-in preset turns it on). A
  layout often draws a long-channel transistor as a **stack** of devices
  in series sharing the gate, where the schematic has one device:

  ```spice
  * schematic
  MN1 out in vss vss nch w=1u l=0.4u
  * layout
  MN1a out in x1 vss nch w=1u l=0.2u
  MN1b x1 in vss vss nch w=1u l=0.2u
  ```

- Two MOS devices are **stacked** when they share a **stack net** and are
  **compatible**:
  - a stack net is not a port, a global or the ground, and exactly two pins
    of the design use it: a `d` or `s` pin of each of the two devices;
  - compatible devices are designed (not `parasitic`), and have the same
    kind and model, the same nets on `g`, `b` and any other pin but `d`
    and `s`, the same `w`, `m` and `nf` (within tolerance), and every other
    parameter equal within tolerance (a parameter present on one device
    only prevents the merge), except `l`, the diffusion parameters `ad`,
    `as`, `pd`, `ps` and the per-finger extraction parameters `nrd`,
    `nrs`, `sa`, `sb`, `sd`. Devices with different `nf` (mixed
    fingering, such as a 2-finger device in series with a 1-finger
    device) are therefore not merged;
  - the placeholder bulk nets of 3-terminal MOS
    ([REQ-PAR-034](../parsing/device-classification.md)) count as the same
    `b` net, so a stack of 3-terminal devices merges; a placeholder and a
    real bulk net differ.
- A **stack** is a maximal chain of stacked devices. Its **end nets** are
  the two nets of its `d`/`s` pins that are not stack nets of the chain.
- **REQ-CMP-034** A stack of two or more devices whose two end nets differ,
  whose devices are all compatible with its first device (in source order)
  and whose `l` are all numeric, MUST be replaced by one device where:
  - the pins `d` and `s` are the two end nets: `d` is the end net reached
    by walking the chain from the first device through its `d` pin, `s`
    the other one; `g`, `b` and other pins are those of the first device;
  - `l` = Σ `l`; `w`, `m` and `nf` are those of the first device;
  - `ad` and `pd` are those of the device that touches the new `d` end net,
    taken from its pin on that net (`ad`/`pd` for a `d` pin, `as`/`ps` for
    an `s` pin); `as` and `ps` likewise for the `s` end net; a value
    missing on that device is dropped;
  - `nrd`, `nrs`, `sa`, `sb`, `sd` are kept only when every device of the
    stack has the same value (within tolerance), and dropped otherwise;
  - the stack nets are left without pins.

  A ring of stacked devices (no end net) or a chain whose two ends are the
  same net is not merged. Neighbours are joined when they are compatible,
  but every device must also be compatible with the first one: when
  values drift along the chain beyond the tolerance (each step within it,
  the ends not), the whole chain is left unmerged rather than split.
- The rules do not depend on `ignore_params` or `compare_params`, so that
  the merge stays valid when parameters are reclassified.
- With `merge_parallel_mos` on, parallel MOS are merged before stacks
  (two fingers on each side of a shared stack net become one device each,
  then a stack) and again after (two parallel stacks become one device).
  Parallel merges of both passes count as `merged_mos`.
- A side-A device `l=0.4u` therefore matches the side-B stack
  `MN1a + MN1b`. The difference summary puts `Σ` only on the parameters
  that a merge of the device summed: `w`, `nf`, `c` and `r` after a
  parallel merge, `r` after a series resistor merge, `l` after a stack
  merge, so that a stack whose length differs reads
  `Σl 400n → 500n (2 merged)` and one whose width differs
  `w 1u → 2u` (the merge count follows a `Σ` part only).

## Reporting

The run summary lists, per side: folded nets and sub-nodes, dropped caps,
dropped shorted devices, and merges per kind (`merged_mos_stacks` counts
the devices that series MOS stack merging removed). These counts appear in the run
header tooltip and in exports.

### Implementation notes (M4)

`internal/compare/reduce` applies steps 3 to 7 per side. Merges keep the
first device (in source order) and append the origins of the others.
Resistors merge only when their values are numeric; capacitors also when
their values are multiples of the same factor.
Series resistors merge per connected chain whose two end nets are the
nets used once in the chain; the internal nets are left without pins.
Parallel MOS devices are grouped by kind, model, `g`, `b`, the unordered
`{d, s}` pair and any other pin; within a group a device joins the first
cluster whose first device has every other parameter equal within
`tolerance` (a parameter present on one device only prevents the merge),
`nrd`, `nrs`, `sa`, `sb` and `sd` excepted. The merge does not depend on
`ignore_params` or `compare_params`, so reclassification keeps it valid.
The keys are computed in parallel over fixed shards.

Series MOS stacks (step 8) are found like series resistors: a stack key
(kind, model, `g`, `b`, other pins) is computed in parallel over fixed
shards, adjacent devices with the same key and compatible parameters
are joined with a union-find over the stack nets, and each chain is then
walked from its first device in source order.
