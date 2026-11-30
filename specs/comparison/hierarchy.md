# Hierarchy

> Status: Draft
> Related: [pipeline](pipeline.md), [device classification](../parsing/device-classification.md#macro-models-and-black-boxes),
> [Subcircuits view](../ui/screens/subcircuits.md)

## Top cell selection

- **REQ-CMP-020** The top cell of a side is chosen in this order:
  1. the user's choice (`--top-a/-b`, Load screen selector);
  2. the DSPF `*|DESIGN` name, if it is a defined cell;
  3. the implicit top level, if it contains elements other than sources;
  4. the only **root** cell (defined, not instantiated by another cell, not a
     black box, not from a model library);
  5. among several roots: the one whose name matches the entry file stem
     (exact, then prefix), else the one with the most flattened devices —
     with `ELAB-W-MULTI-TOP`;
  6. none: `ELAB-E-NO-TOP` (fatal).
- The Load screen selector lists root cells first, then all other cells.
- Ports of the top cell are the **port anchors** for matching. The implicit
  top level has no ports; globals still anchor.

## Mode 1: flatten both (default)

- Every instance is replaced by its cell's content, recursively, except black
  boxes. Device paths join instance names with `.` (`XI3.XI1.M0`).
- Instance parameters are evaluated per instance; multipliers multiply down
  the hierarchy (`X1 m=2` containing `M1 m=3` gives `m=6`).
- Recursion is detected (`ELAB-E-RECURSION`); depth is limited to 256.
- **Virtual hierarchy.** A flat side whose names contain separators
  (`XI3.M0`, `XI0/MN12`) gets a virtual hierarchy built from name prefixes.
  It is used only for grouping in the *Subcircuits* view and for the `path:`
  filter, never for matching.

## Mode 2: per subcircuit

Compares cell **definitions** pairwise, like hierarchical LVS.

- Cells are paired by normalised name, plus `cell_map` entries
  (`{ "wl_drv" = "wl_driver" }`).
- Each cell pair is compared on its own: ports anchor by name (falling back to
  position when names differ but counts are equal), and child instances are
  leaf devices of kind `blackbox` whose model is the child cell's pair key.
- **REQ-CMP-021** Per-subcircuit mode requires both sides to define the
  compared cells. If one side is flat, the option is disabled in the UI with
  the reason ("B is flat: only *Flatten both* is available") and refused in
  batch mode with a usage error.
- Results carry the cell pair of every device pair; the *Devices* view adds a
  cell selector and the *Subcircuits* view shows one row per cell pair.

## Subcircuit statuses

| Status | Meaning |
| --- | --- |
| `identical` | All device pairs identical (within tolerance). |
| `differs` | At least one difference; the count is shown. |
| `a-only` / `b-only` | Cell defined (and used) on one side only. |
| `unused` | Defined but not reachable from the top cell (listed, not compared). |

In flatten mode, the same table is built from the (real or virtual) hierarchy
of side A: each row is an instance path with the number of differences below
it, so users can locate where differences concentrate.

## Implementation notes (M4)

- `internal/elab` chooses the top cell (`top_reason` in the result:
  `user`, `dspf-design`, `implicit`, `only-root`, `file-stem`,
  `file-stem-prefix`, `most-devices`) and flattens it. Top-level elements
  are expanded in fixed shards of 1024 in parallel, each with its own
  parameter scopes and net table; shards are merged in order, so net and
  device order do not depend on the number of workers.
- Subcircuit parameters are scopes chained to the global scope: instance
  overrides are evaluated in the caller's scope, defaults in the cell's.
  An instance without overrides reuses one scope per cell. `m` (also
  `mult`, `multi`) on an instance is a multiplier unless the cell declares
  it as a parameter.
- Net names inside instances are the instance path and the local name
  joined by `.`; globals and node `0` are the same net everywhere. An
  instance with fewer nodes than ports gets internal nets for the missing
  ports.
- Only mode 1 is implemented; `hierarchy = per_subckt` is still refused
  (REQ-CMP-021 is open). The virtual hierarchy of a flat side A is built
  for the Subcircuits view since M6 ([Subcircuits](../ui/screens/subcircuits.md#implementation-notes-m6));
  the `path:` filter matches its prefixes with globs. The `subcircuits` table
  of the result lists every instance path of side A with its cell, its
  devices on both sides and the differences below it.
