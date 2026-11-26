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
→ `pn`), other pins keep their role.

- Device label: `(kind, model key, pin-class counts)`. With `match_model =
  false`, the model is left out (for migrations where models were renamed and
  no `model_map` exists).
- Parameters are **not** part of labels: a resized device still matches its
  counterpart. They are used only to break ties.

## Anchors

Anchors are pairs known before matching. They come from the options shown on
the Load screen:

| Option | Values | Anchors |
| --- | --- | --- |
| Net names (`net_names`) | `exact` | Every net whose normalised name exists on both sides, plus ports and globals. |
| | `ports` (default) | Top-cell ports and global nets with equal names. |
| | `auto` | None from names; only ground (if merged) and `net_map`. |
| Ignore instance names (`ignore_instance_names`) | `true` (default) | No device anchors; names only break ties. |
| | `false` | Devices with equal normalised paths and compatible labels are anchored. |
| `net_map` | user pairs | Always anchors (e.g. `{ "VDDA" = "VDD" }`). |

Nets that are anchors on one side but have no counterpart are matched by
topology like any other net and reported in the *Net mapping* view.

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
   symmetric structures such as bit slices), pick one pair per class with the
   ordering below, commit it, and resume step 2. Independent classes are
   tie-broken in the same pass to bound the number of passes.
6. **Partial pairing.** When no class can be committed or tie-broken, classes
   with unequal counts are resolved by a local assignment (Hungarian algorithm
   on classes of up to 64 × 64, greedy above) using the similarity score below;
   pairs with a score below `partial_match_threshold` (default 0.5) are not
   made.
7. **Leftovers.** Unpaired devices are `a-only` / `b-only`. Each gets a
   *closest candidate* hint: the unpaired device of the other side with the
   highest similarity score, if any.
8. **Nets by vote.** Unpaired nets are paired when the pins of paired devices
   that touch an A net land, on side B, on a single B net for at least half of
   those pins (method `vote`).

### Tie-breaking order

1. More already-paired neighbours in common.
2. Equal normalised name (always allowed as a tie-breaker, even with
   `ignore_instance_names`).
3. Smaller parameter distance (sum of relative differences of compared
   parameters).
4. Source order on side A, then on side B (deterministic).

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
| `anchor-user` | From `net_map`. |
| `topology` | Unique after refinement. |
| `tie-break` | Chosen within a symmetric class (class size recorded). |
| `partial` | Local assignment with score < 1 (some terminals differ). |
| `vote` | Nets only: majority of paired pins. |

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
