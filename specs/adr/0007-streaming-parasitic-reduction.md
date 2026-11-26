# 0007. Reduce parasitic elements while parsing instead of storing them

> Status: Proposed
> Date: 2026-11-26

## Context

nvn must be usable on 100 GB extraction netlists: up to about two billion
parasitic resistors and capacitors per side. Even at 50 bytes per element,
storing them would need ~100 GB of memory before any comparison work. Yet the
comparison only needs, from parasitics: which net each sub-node belongs to,
and the total capacitance (and count) per net pair, with a few examples to
show.

## Decision

- Parasitic elements are reduced **while their chunk is parsed**: resistors
  resolve sub-nodes to nets (DSPF net sections, then sub-node naming, then a
  compact union-find for the rest) and are dropped; capacitors are summed per
  net pair with exact fixed-point arithmetic, keeping only the largest
  contributors with their locations.
- The full list of contributors is obtained on demand by re-reading the
  relevant file ranges.

See [reduction](../comparison/reduction.md#streaming-reduction) and
[capacitance](../comparison/capacitance.md#aggregation-per-side).

## Alternatives considered

| Option | Why not |
| --- | --- |
| Store every element in compact arrays | Memory grows with element count: tens of GB at XL, beyond typical LSF memory limits. |
| Spill elements to a disk database (SQLite, LMDB) | Doubles the I/O of a 100 GB input, adds a dependency, and still needs a pass to aggregate. |
| Memory-map the input and index elements | Index alone is gigabytes; NFS page-cache behaviour is unpredictable. |

## Consequences

- Memory depends on nets, designed devices and net pairs only.
- *Show all* for a large pair costs a re-scan (fast for DSPF thanks to section
  byte ranges; a parallel scan otherwise).
- `parasitic_resistors = "keep"` stays available but is only practical for
  smaller inputs.
- `nvn parse --json` exposes aggregates, not individual parasitic elements.
