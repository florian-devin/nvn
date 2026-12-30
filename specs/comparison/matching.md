# Matching

> Status: Draft
> Related: [ADR-0005](../adr/0005-matching-by-partition-refinement.md), [normalisation](normalization.md),
> [parameter diff](parameter-diff.md), [Devices view](../ui/screens/devices.md)

Matching pairs the devices and nets of A and B. It uses **connectivity** first;
names are used only as configured.

## Graph model

Each side is a bipartite graph: device vertices and net vertices. An edge
joins a device to the net on one of its pins and is labelled with the pin's
**class**: permutable pins share one class (MOS `d`/`s` → `sd`, R/C/L `p`/`n`
→ `pn`), other pins keep their role. Black-box pins declared by `pin_swap`
share a class too ([REQ-PAR-037](../parsing/device-classification.md#pin-roles-and-permutability)).

- Device label: `(kind, model key, pin-class counts)`. With `match_model =
  false`, the model is left out (for migrations where models were renamed and
  no `model_map` exists). A pair whose models differ then lists `model` as
  a changed parameter ([parameter diff](parameter-diff.md)). The Load
  screen sets it with the *Match model names* switch.
- The substrate pin of a resistor, capacitor, inductor or diode is not part
  of the label either: a device that has lost it is compared with its
  counterpart, with a connection difference.
- Parameters are **not** part of labels: a resized device still matches its
  counterpart. They are used only to break ties.

## Anchors

Anchors are pairs known before matching. They come from the options shown on
the Load screen:

| Option | Values | Anchors |
| --- | --- | --- |
| Net names (`net_names`) | `exact` (default) | Every net whose normalised name exists on both sides, plus ports and globals. |
| | `ports` | Top-cell ports and global nets with equal names. |
| | `auto` | None from names; only ground (if merged) and `net_map`. |
| Ignore instance names (`ignore_instance_names`) | `true` | No device anchors; names only break ties. |
| | `false` (default) | Devices with equal normalised paths and compatible labels are anchored. |
| `net_map` | user pairs | Always anchors (e.g. `{ "VDDA" = "VDD" }`). |
| `device_map` | user pairs | Always anchors ([manual device pairs](#manual-device-pairs)). |

Nets that are anchors on one side but have no counterpart are matched by
topology like any other net and reported in the *Net mapping* view, except
ground:

- **REQ-CMP-048** A ground net MUST NOT be paired by topology, tie-breaking
  or vote with an internal net of the other side: a bulk that leaves ground
  for a floating net is a difference. Ground may be paired with a port or a
  global net (`0` on one side, a port `vss` on the other), with any net
  when the other side names no port and no global net, and with the net
  that `net_map` gives. The devices around the two nets are still matched
  as if the nets were at the same place, so that each one shows its own
  connection difference.

## Mutual inductances

- **REQ-CMP-047** A mutual inductance MUST be compared by the inductors that
  it couples, in any order, as well as by its coupling. Each inductor it
  names is a pin (`l1`, `l2`, …), which is on the net of its counterpart
  when the two inductors are paired. An inductor is looked up in the cell
  instance of the mutual inductance; a name that no inductor has is
  compared as a parameter (`inductor1`, …).
- The inductors themselves do not change status: a coupling that one side
  does not have is one difference, on the mutual inductance.

## Substrates

- **REQ-CMP-049** The substrate net of resistors, capacitors, inductors and
  diodes (CDL `$SUB=`) MUST be compared as a pin. When a side has devices of
  a kind and model and gives none of them a substrate, as SPICE netlists do,
  that pin is left out on the other side, and `CMP-I-SUBSTRATE` says so.

## Manual device pairs

When matching cannot pair two devices that the user knows to be the same
(a device rebuilt with another topology around it, a symmetric structure
tie-broken the wrong way), the user pairs them by hand: *Pair with…* in
the [Devices view](../ui/screens/devices.md#pairing-devices-by-hand), or
the `device_map` option in a [configuration file](../config/presets-and-config.md#comparison-options)
or with `--set`.

```toml
[options]
device_map = [["MN12", "XI3.M0"], ["XBUF.MP1", "XBUF.MP1_2"]]
```

- **REQ-CMP-044** Every `device_map` entry `[A path, B path]` whose two
  devices exist and have the same device kind MUST be an anchor: the two
  devices are paired whatever their models, parameters and connections,
  before any other device anchor, and matching continues around them as
  around any other anchor. The pair records the method `manual`.
- Paths are written as the Devices view shows them (the A and B paths of
  a row), and are normalised like device names
  ([normalisation](normalization.md#names)) before they are looked up. A
  path also finds a merged device through the path of any element merged
  into it ([reduction](reduction.md)). In
  [per-subcircuit mode](hierarchy.md#mode-2-per-subcircuit), and in
  [all-cells mode](hierarchy.md#all-cells-no-top-cell) (a side without a
  top cell), the paths carry the cell prefix of the rows (`inv.MN1`); an
  entry applies to the cell pair whose prefixes both paths start with,
  and an entry that matches no compared cell pair is skipped with
  `CMP-W-DEVICE-MAP`.
- Each manual row reports the entry that made it, as written (it may
  differ from the row's paths in case, separators, or through a merged
  element), so that the UI can remove exactly that entry.
- **REQ-CMP-045** An entry that cannot be applied MUST NOT stop the
  comparison: it is skipped and reported with `CMP-W-DEVICE-MAP`, which
  names the entry and the reason — a path that names no device, devices
  of different kinds, or a device already paired by an earlier entry
  (the first entry wins).
- A manual pair is compared like any other pair: its parameters, model
  and connections are classified as usual, so pairing two devices whose
  nets differ gives a `conn` row, not an identical one. The explanation
  reads "Paired by hand — 3/4 terminals, model differs. Names differ."
- **REQ-CMP-046** In a circuit without symmetry, comparing with a
  `device_map` whose entries repeat pairs that matching makes anyway MUST
  give the same pairs and statuses as comparing without it; only the
  method of those pairs becomes `manual`.
- Manual pairs are not heuristic: they do not count in
  `CMP-W-PARTIAL-MATCH`.

## Algorithm: anchored colour refinement with local commits

- **REQ-CMP-040** Matching MUST be computed with the following procedure (or
  one proven to give the same pairs):

1. **Initialise colours.** Anchored pairs get a shared unique colour; other
   devices get the colour of their label; other nets get colour `free`.
   Colours are computed with the same hash function on both sides so that
   equal colours mean "indistinguishable so far".
2. **Refine with growing radius.** In round *r*, the colour of every unpaired
   vertex becomes `hash(colour, sorted multiset of (edge class, neighbour
   colour))`. Paired vertices keep their pair colour, so a structural
   difference only changes colours within distance *r* of it.
3. **Commit unique classes.** After each round, every colour class that holds
   exactly one unpaired A vertex and one unpaired B vertex becomes a pair.
   Committed pairs get a fresh shared colour and refinement continues.
4. **Stop rule for a phase.** When a round commits nothing and the partition
   no longer splits, go to tie-breaking.
5. **Break ties.** For classes with equal counts on both sides (> 1, i.e.
   symmetric structures such as bit slices), pick **one** pair with the
   ordering below, commit it, and resume step 2 before the next one: a
   second choice made at the same time could contradict the first. Before
   that, what tells the vertices of a class apart splits it
   ([telling ties apart](#telling-ties-apart)). The classes that hold equal
   names come first, then the devices that their parameters tell apart, then
   the other devices, then the nets.
6. **Extension.** When no class can be committed or tie-broken, matching goes
   on step by step from the pairs already made
   ([extension](#extension-around-a-difference)).
7. **Partial pairing.** What extension leaves, mostly devices whose nets
   contradict each other, is resolved by a local assignment (Hungarian algorithm
   on classes of up to 64 × 64, greedy above) using the similarity score below;
   pairs with a score below `partial_match_threshold` (default 0.5) are not
   made. Among assignments of equal total score, pairs of devices with equal
   normalised names are preferred, then smaller parameter distance (the
   tie-breaking order without criterion 1). In classes solved by the
   Hungarian algorithm, a choice that stays arbitrary (another candidate
   ranks the same) waits while other pairs can be made, and unpaired nets
   are then paired by vote (step 9) before the next partial pass.
8. **Leftovers.** Unpaired devices are `a-only` / `b-only`. Each gets a
   *closest candidate* hint: the unpaired device of the other side with the
   highest similarity score, if any.
9. **Nets by vote.** Unpaired nets are paired when the pins of paired devices
   that touch an A net land, on side B, on a single B net for at least half of
   those pins (method `vote`).

### Telling ties apart

Refinement sees neither parameters nor loops: two blocks of different sizes
between the same nets, or two rings of different lengths, look the same to it.

- **REQ-CMP-055** Blocks that connectivity alone does not tell apart MUST NOT
  be paired crosswise when their parameters or the circuit around them say
  which is which, whatever their names, order and hierarchy.

1. **Shapes.** A class is split by the pins that a device has on one net (a
   gate on its own drain).
2. **Sizes.** Without equal names, a class of devices is split by the values
   of the compared parameters, and a class of nets by the values of `ad`,
   `pd`, `nrd` and `as`, `ps`, `nrs` of the MOS ends on them: values within
   0.1 % of each other count as one, then values within 1e-6. Only
   values that as many vertices of each side have are set apart, and only
   when that is at least half of the class: the others are next to a
   difference. Refinement resumes after each split and carries it to the
   devices and nets around. Pairs made this way have the method `topology`:
   nothing was chosen.
3. **Walks.** What is left needs a choice. Up to four A vertices, taken all
   over the class, are followed step by step on both sides, as in
   [extension](#extension-around-a-difference), with each of up to 64 B
   vertices. The first pair whose surroundings show no difference is taken,
   else the one that goes furthest, else the first in source order. All the
   walks of a comparison together go through four times the circuit and 2^20
   vertices at most; after that, source order decides.

### Extension around a difference

In a regular structure (a chain, an array, identical slices), all devices
look alike, and their place is only known from the pairs around them. A
missing device changes the colours of everything that no pair separates from
it, so refinement stops there. Pairing the rest by similarity alone would
shift the whole structure.

- **REQ-CMP-054** A device removed, added or rewired in a regular structure
  whose names all differ between the sides MUST be reported as one
  difference. Several such changes MUST stay local: the number of
  differences grows with the number of changes, not with the size of the
  structure.
- **REQ-CMP-057** A net that its paired neighbours tell apart together, as
  the address bits of a memory row, MUST be paired from them before
  anything is chosen among look-alike candidates, even when unpaired
  neighbours differ. Two nets MUST NOT be paired from a few devices alone
  while one has several times the pins of the other (a word line and the
  inside of a buffer added in front of it) and something else can still be
  paired.

Extension applies the first of these rules that makes a pair, then refines
and starts again:

1. A device is paired with the only device of the other side that shares the
   most nets with it (at least `partial_match_threshold` of its pins) and
   contradicts it on none; the choice MUST be the same seen from both sides.
   A contradiction is a pin on a paired net that the other device does not
   reach. A net is paired when all the paired devices around it agree, on
   both sides; a single device is enough only if the devices around the two
   nets are of the same kinds. A net, or a device whose other nets would then
   be opposite each other, waits for rule 7 when one of the two nets has more
   than 3 times the pins of the other, plus 2.
2. A net is paired by its **clues**. A clue is a device between the net and
   paired nets: its label, its pin on the net, and those nets; unpaired nets
   give none. First, two nets that alone have the same clues (at least two)
   are paired. Then come the nets with most clues in common, weighted by
   rarity: at least half of the clues of both, more than with any other net,
   and the same choice seen from both sides.
3. A net is paired by majority.
4. A device with several candidates is paired by equal name, then by the
   radius up to which the neighbourhoods are the same, then by parameter
   distance.
5. The candidates of an undecided net or device are **explored**: each one is
   followed on both sides, without pairing anything, until the sides have
   contradicted each other a few times. The candidate that goes furthest
   wins; differences of parameters count against it. Two such choices are
   made together only when their explorations do not meet.
6. In a part of the circuit that no pair reaches (a ring oscillator, a part
   between two differences), two nets with the same neighbourhood are paired
   after an exploration, the rarest neighbourhoods first: first the nets
   whose exploration meets no difference at all, then those with devices of
   the same sizes around them. Blocks that only differ by their sizes MUST
   NOT be exchanged when each has its counterpart. Nets with other sizes are
   only paired once partial pairing and votes make no pair, the closest sizes
   first.
7. The nets and devices that waited because of the number of pins are looked
   at again, by rules 3 and 4. This comes before the last nets of rule 6.

Limits: when a memory is compared without any known port, its rows and
columns are interchangeable, and many changes can still shift them. A buffer
added in front of every word line separates the rows from their addresses:
the number of differences is right, but the rows may be exchanged. When a part of a regular structure is cut off at both ends, nothing
gives its position but its length and its own differences, and its devices may
be paired with a neighbouring part. A device resized to exactly the size of
another device of the same structure may be exchanged with it.

### Interchangeable groups

A pair chosen among look-alike candidates is as good as another one: the
rows of a memory compared without its port names can be exchanged, and the
result shows no difference. Reading such a pair as "this row of A is that row
of B" would be wrong.

- **REQ-CMP-058** nvn MUST report the devices and nets that nothing tells
  apart, by **interchangeable groups**. A device or net of a side is in the
  same group as another one when an exchange of the two, along with what is
  around them, leaves that side unchanged: same connections, same models, same
  compared parameters. Reporting them MUST NOT change the pairs, the
  differences, the verdict or the exit code.

1. The classes that refinement leaves before the first choice are the
   candidates. When there is none, the work ends here.
2. They are split, each side alone, by what decides without choosing: shapes
   and sizes ([telling ties apart](#telling-ties-apart), values within 1e-6
   count as one), models, and pairs with equal names. All compared
   parameters of the side count, also when the other side has no such device
   or does not write them, and the drain and source parameters count with the
   net that they are on. Refinement resumes after each split.
3. They are split by the part of the circuit that they are in: two rings of
   different lengths are not interchangeable. The parts are what stays
   connected without the classes of one vertex, then of at most 2, 4, 8, …
4. The classes of A and of B that a pair links are one group. A device of A
   may thus be in a group because its partner has look-alikes in B: of four
   equal rows, one of which lost a device in B, any row of A can be the
   damaged one. Unpaired members count too: which one has no partner is as
   arbitrary. A group without any pair is not reported.

Each device row and net row carries the number of its group (`group`, from 1),
and its explanation says how many others there are. The summary counts the
groups and the rows in them, `CMP-I-INTERCHANGEABLE` says it in the
diagnostics, and `group>0` or `group:3` lists them
([query language](../filtering/query-language.md)). To decide a group, anchor
one of its members: keep the port names, or give a `net_map` or `device_map`
entry.

Limits: a pair outside any group is not proven right; around a difference it
may still be a guess (`tie-break`, `partial`, `vote`). Equal names count as a
proof, even when they are equal by chance. Capacitance and resistance folded
into nets do not take part in matching: nets that only they tell apart are in
a group. In rare, very regular circuits the procedure may put in one group
devices that no exchange maps to each other.

### Tie-breaking order

1. More already-paired neighbours in common.
2. Equal normalised name (always allowed as a tie-breaker, even with
   `ignore_instance_names`).
3. Smaller parameter distance: the sum of the relative differences of the
   compared parameters. A parameter that one device does not have counts as
   its default (`param_defaults`); without a default it weighs less than any
   real difference of values (0.01).
   The drain and source parameters of a MOS device are compared per net
   ([REQ-CMP-053](parameter-diff.md#drain-and-source-parameters)) as far as
   the nets paired or refined so far tell its direction, else by name.
4. The walk that goes furthest without a difference
   ([telling ties apart](#telling-ties-apart)).
5. Source order on side A, then on side B (deterministic).

### Similarity score (partial pairing and closest candidate)

`score = (pins whose nets are paired with each other) / (pin count)`,
required kind and model equality (respecting `model_map` and `match_model`),
ties broken by parameter distance.

## Pairing methods

Every device pair and net pair records **how** it was made, shown in the UI
(e.g. "Matched by connectivity — 4/4 terminals, same model. Names differ."):

| Method | Meaning |
| --- | --- |
| `anchor-name` | Anchored by equal name. |
| `anchor-port` | Anchored as port or global. |
| `anchor-user` | Nets only: from `net_map`. |
| `manual` | Devices only: from `device_map` ([manual device pairs](#manual-device-pairs)). |
| `topology` | Unique after refinement, or after a split by shapes or sizes. |
| `tie-break` | Chosen within a symmetric class (class size recorded). |
| `partial` | Local assignment with score < 1 (some terminals differ). |
| `vote` | Nets only: majority of paired pins, or clues in common ([extension](#extension-around-a-difference)). |

## Guarantees

- **REQ-CMP-041** Comparing a netlist with a copy in which all instance names
  and internal net names are randomly renamed and all statements shuffled MUST
  report zero differences in `auto` and `ports` modes.
- **REQ-CMP-042** A single extra device on side B MUST produce exactly one
  `b-only` device and no other difference, in a circuit without symmetry
  around that device.
- **REQ-CMP-043** Matching MUST run in O((V + E) log V) per refinement pass
  and meet the [performance targets](../architecture/performance.md).
- If heuristics (tie-breaking or partial pairing) were needed,
  `CMP-W-PARTIAL-MATCH` reports how many pairs depend on them.

## Implementation notes (M4)

`internal/compare/match` implements the procedure on one partition of
both sides (A and B vertices together), so that a colour is a class and
"equal colours" means "same class":

- Refinement splits classes by the multiset of pin classes of their edges
  to a splitter class (a 64-bit sum of per-pin-class hashes), and only
  the smaller parts of a split become splitters (Hopcroft), so a pass is
  O((V + E) log V) (REQ-CMP-043). Splitters are processed in rounds; a
  class with one A and one B vertex is committed and frozen (never split
  again) once it has survived one more round, or when refinement is
  stable. Next to a structural difference, two unrelated vertices can
  look unique together for a round (a net that lost a pin on one side has
  the degree of a net that gained one); waiting one round avoids freezing
  such a pair. On random circuits with one mutation, 2 cases in 500 still
  spread beyond the mutated device, against 6 when committing at once.
- Anchors start as frozen pairs; other devices start in one class per
  label, nets that are connected (or anchored) in one free class. Nets
  without pins take no part in matching and are not reported.
- Heuristic pairs (tie-break, partial) give each vertex a frozen class of
  its own; the two classes are linked and refine as one colour.
- Tie-breaking looks at the classes that changed since it last did, one
  cursor per kind of tie, so that its cost does not depend on the number
  of classes. Without equal names, it takes the closest pair of a class of
  at most 16 devices per side, else the closest pair of the first 16 A
  devices, so that a resized device does not take the counterpart of
  another one. Criterion 1 (paired
  neighbours in common) is not evaluated: in a stable partition every
  member of a class has the same neighbour colours, so it always ties.
- Partial pairing groups unpaired devices by label. Groups of up to
  64 × 64 are solved with the Hungarian algorithm (score first, then
  equal normalised paths, then parameter distance, as one cost whose
  terms are scaled so that each criterion only breaks ties of the one
  before); larger groups are paired greedily among candidates that share
  one of the two least connected paired nets of the device, in the same
  order. In a Hungarian group, a pair is *ambiguous* when another
  candidate of its A or B device ranks the same (equal score, name
  equality and distance); greedy pairs are never ambiguous, since
  deferring them commits only a few pairs per pass and each greedy pass
  is quadratic in the group (a 1,000-inverter chain with other names went
  from 2 s to minutes). Each pass commits only the pairs with the best
  score found in it, taken among the unambiguous pairs when at least one
  reaches `partial_match_threshold`, else among all pairs; then
  refinement runs again. A pair whose pins are all on counterpart nets once matching
  ends is recorded as `topology`; only pairs whose final score is below
  1 are `partial`, and only those and tie-breaks count for
  `CMP-W-PARTIAL-MATCH`.
- Extension (`extend.go`, `explore.go`) starts only when devices are left on
  both sides, so identical circuits do not pay for it. It keeps work lists:
  a new pair queues the devices and nets it touches, so a step costs what it
  changes and not the size of the circuit. Neighbourhoods are colours of
  radius 1 to 6, computed once in parallel for the vertices still unpaired.
  A net with more than 1024 pins does not tell where a device is. A device
  with more than 16 equal candidates waits until another of its nets is
  paired. An exploration stops after 512 device pairs or 4 contradictions;
  those that must meet no difference have a total budget proportional to the
  circuit.
- Interchangeable groups (`groups.go`) reuse the partition: the vertices of
  the classes that have several vertices of one side when refinement is first
  stable are listed, and only those are refined again after matching, the two
  sides in parallel. A comparison that names or connections decide pays
  nothing. An SRAM of 200,000 MOS without any known port, where nearly
  everything is interchangeable, takes about 15 % more time and 10 % more
  memory.
- Clues (`evidence.go`) are kept for the unpaired nets of at most 1024 pins,
  and updated only next to new pairs, in parallel. Paired nets with more pins
  than that give none. The clues of a net are indexed one by one and as a
  whole, so that equal nets are found at once. For the others, the 32 rarest
  clues choose 16 candidates, which are compared by all their clues; a net
  with more equal candidates waits for other clues. The work is limited to 32
  times the edges of the circuit and 2^22; rules 3 to 7 go on after that. A
  damaged SRAM of 200,000 MOS takes the time that it took without clues.
- In partial pairing and for the closest candidates, the devices of a net
  with more than 1024 pins are not all compared: only the 64 with the closest
  sizes, and the one of the same name. Sizes are up to four compared numeric
  parameters that both sides have, `w` and `l` first; ignored parameters and
  junction areas and perimeters (`ad`, `ps`, …) have no part in them. A few are also taken by rank among all, so
  that devices larger than all of the other side do not compete for the same
  ones. Two unrelated circuits of 8,000 MOS take 1 to 2 s; the time was
  quadratic before.
- When extension and tie-breaking make no pair and the last partial pass left
  ambiguous pairs waiting, unpaired nets are first paired by vote
  (step 9) and frozen into the partition. Otherwise partial pairing runs
  first, and nets are paired by vote only when it makes no pair: voting
  before every partial pass multiplied the passes (500 cells of a chain
  against a DSPF with 1 % of the NMOS removed went from 0.5 s to 20 s).
  The loop then resumes. A difference can leave nets with no paired neighbour, whose devices then
  score 0, and voting lets partial pairing recover them step by step.
  The final votes run up to four passes, since a net paired by vote can
  change the pin correspondence of its devices. The pin correspondence
  of a device pair maps each A pin to a B pin of the same class,
  preferring pins whose nets are already paired with each other, then
  the same role.
- An internal net whose degree differs between the sides (a sampling
  net shared by symmetric slices, when it is not a port, and an edge
  dummy whose gate moves from ground to it) never shares a class with
  its counterpart, and the colours of everything around it split A from
  B: refinement alone can then commit nothing beyond the anchors, and
  matching proceeds by partial pairing and votes. Three rules keep the
  pairs right there. Equal names break ties of equal score
  (`testdata/compare/dummy-gate-moved`). Without them (names differ, as
  between a schematic and a layout), ambiguous pairs wait: the
  unambiguous ones (the switches driven by their own control net) go
  first, and voting before the next partial pass pairs the slice nets
  they reach, so that the equal-score dummies then score differently
  (`testdata/compare/dummy-gate-moved-renamed`). This holds while the
  symmetric devices of one label are at most 64 per side; in larger
  groups the greedy pairing still follows source order. Before these rules, the
  equal-score dummies were assigned by index, shifted by one slice, and
  every slice after the change was reported as `conn`.
- Building the graph and labels is linear and, since M8, runs over fixed
  shards of devices on the pool (labels, pin-class mixes, device
  adjacency; the net adjacency is one linear pass in device order, so
  the graph does not depend on the number of workers). Refinement,
  tie-breaking and partial pairing run on one worker. They poll the
  job's cancellation between refinement steps and stop with an empty
  result that the caller discards (REQ-GEN-025).
