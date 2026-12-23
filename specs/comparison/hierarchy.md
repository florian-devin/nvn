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
  5. among several roots: the one whose name is the entry file stem
     (case-insensitive: `top.sp` defining `top` and a spare cell);
  6. otherwise **no top cell** — the comparison compares every subcircuit
     with the subcircuit of the same name
     ([all cells](#all-cells-no-top-cell), REQ-CMP-022);
  7. no root at all: `ELAB-E-NO-TOP` (fatal).

  Where one cell must still be elaborated as a whole for a side without a
  top cell (the side summary of the Load screen), the root whose name
  starts like the entry file stem (or the stem like it), else the one with
  the most flattened devices, stands for the side, with
  `ELAB-W-MULTI-TOP`.
- The Load screen selector lists root cells first, then all other cells.
- Ports of the top cell are the **port anchors** for matching. The implicit
  top level has no ports; globals still anchor.

## Mode 1: flatten both (default)

- Every instance is replaced by its cell's content, recursively, except black
  boxes. Device paths join instance names with `.` (`XI3.XI1.M0`).
- Conditional blocks that depend on the parameters of a cell are chosen
  per instance (REQ-PAR-027).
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
- A definition **nested** in another cell is a cell of its own, named by its
  path (`outer.inner`), so that two cells `inner` nested in different cells
  are not confused. It is paired with the definition of the same name nested
  in the counterpart of the enclosing cell, whatever the name of that
  counterpart; `cell_map` names it by path
  (`{ "outer.inner" = "outer.core" }`, or `= "inner"` for a top-level cell).
  A nested definition is compared with the default parameters of the cells
  that enclose it. It is not paired automatically with a top-level
  definition: the instances of two cells of the same name that are not
  paired with each other differ (`outer.inner` against `inner`).
  `cell_map` pairs compared cells only: black boxes (an empty nested cell)
  are paired with `model_map`, which also names nested cells by path.
- **REQ-CMP-021** Per-subcircuit mode requires both sides to define the
  compared cells. If one side is flat, the option is disabled in the UI with
  the reason ("B is flat: only *Flatten both* is available") and refused in
  batch mode with a usage error.
- Results carry the cell pair of every device pair; the *Devices* view adds a
  cell selector and the *Subcircuits* view shows one row per cell pair.

## All cells (no top cell)

A file or folder that defines several unrelated subcircuits — a cell
library, flat cells extracted one by one — has no top cell (rule 6 above).

- **REQ-CMP-022** When a side has no top cell (several roots, none named
  like the entry file, and neither a user top, a DSPF design nor
  top-level elements decide), the comparison
  MUST compare every subcircuit definition of A (nested ones by path) with
  the definition of the same name on B, and the other way round, instead of
  picking one root. It runs as the per-subcircuit mode (mode 2) with
  these differences:
  - it is chosen automatically, whatever `hierarchy` is set to, and
    reported with `CMP-I-ALL-CELLS` (the roots of each side without a top
    cell);
  - every definition that is not a black box, nor nested in one, is
    compared once, whether instantiated or not: there are no `unused` cells, and a
    definition defined on one side only is `a-only` or `b-only`;
  - cells are paired by normalised name and `cell_map` only (no special
    pairing of two top cells), on both sides — a user top chosen for the
    other side is not used;
  - a side made of flat cells is accepted (`CMP-E-FLAT` does not apply);
  - instance counts are counted from every root (a root counts once).
- Choosing a top cell on the side without one (`--top-a/-b`, the Load
  screen selector) gives the previous behaviour: one cell is compared, as
  in mode 1 or 2.
- The Load screen tells which side has no top cell and lists its roots;
  the result's options show `hierarchy = per_subckt` and `all_cells =
  true`.

## Subcircuit statuses

| Status | Meaning |
| --- | --- |
| `identical` | All device pairs identical (within tolerance). |
| `differs` | At least one difference; the count is shown. |
| `a-only` / `b-only` | Cell defined (and used) on one side only. |
| `unused` | Defined but not reachable from the top cell (listed, not compared). |

A cell on one side only that holds parasitics and no device has no device
row. It counts as **one difference** of the result and of its row, and as a
topology difference, so that it is never reported as `0 differences`; the
text summary lists it as a `cell`. This also applies when the other side
only has a black box of that name (an empty cell). A cell with devices
counts its devices, as before; a cell whose devices are excluded by the
scope, or which only holds excluded sources, counts none. Waivers cover
device rows and scope filters exclude devices only: to accept such a cell,
list it in the reading option `blackbox_cells`, by path when it is nested
(`outer.inner`; the plain name selects every cell of that name). A renamed
cell counts once on each side: pair it with `cell_map`.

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
- Subcircuit parameters are scopes chained to the global scope, or, for a
  nested definition, to the scope of the enclosing cell's instance:
  instance overrides are evaluated in the caller's scope, defaults in the
  cell's. An instance without overrides reuses one scope per cell (per
  instance of the enclosing cell for a nested definition). `m` (also
  `mult`, `multi`) on an instance is a multiplier unless the cell declares
  it as a parameter.
- Net names inside instances are the instance path and the local name
  joined by `.`; globals and node `0` are the same net everywhere. An
  instance with fewer nodes than ports gets internal nets for the missing
  ports.
- The virtual hierarchy of a flat side A is built for the Subcircuits
  view since M6 ([Subcircuits](../ui/screens/subcircuits.md#implementation-notes-m6));
  the `path:` filter matches its prefixes with globs.

## Implementation notes (M6)

Mode 2 is implemented in `internal/compare/subckt.go`:

- `elab.Cells` chooses the top cell as in mode 1 and lists the
  definitions reachable from it, nested ones included, depth first, with the number of times
  each one is instantiated in the flattened hierarchy; the other
  definitions that are not black boxes are *unused*. A side whose top
  cell instantiates no subcircuit is flat: the mode is refused with
  `CMP-E-FLAT` (REQ-CMP-021); the Load screen and `POST /runs` check it
  from the side summary before a job starts.
- The top cells are paired whatever their names; other cells by
  normalised name (case folded like net names), `cell_map` first. A cell
  used on one side whose counterpart is defined but unused on the other is
  still compared. A used cell without counterpart is compared against an
  empty design, so its devices are `a-only` / `b-only`.
- Each pair is elaborated with the cell as top and its subcircuit
  instances kept as black-box devices whose model is the child cell;
  paired cells with other names are added to `model_map`. When the port
  names differ but the counts are equal, the ports are anchored by
  position through `net_map`, and the pins of the black boxes of that
  cell on side B take the A port names. Black-box pin roles are compared
  without case when names are case-insensitive.
- Pairs are compared one after the other, each using every worker. The
  comparisons are joined into one result: device paths, net names and
  capacitor names are prefixed with the cell name (`inv.MN1`, `inv.a`),
  so `path:inv` and `cell:inv` select a cell's devices, and the Devices,
  Capacitance and Net mapping views work unchanged. The names of a nested
  definition are prefixed with its path (`outer.inner.R1`), so
  `path:outer` also selects the cells nested in `outer`, and `cell=outer`
  only its own devices; a `device_map` entry belongs to the innermost
  cell it names.
- The model of a black box is the path of the cell its instance refers to,
  nested definitions first: instances of cells that are not paired have
  different models, so they never compare as identical.
- The `cells` table of the result lists every pair with its status
  (`identical`, `differs`, `a-only`, `b-only`, `unused`), devices,
  instances and differences. The `subcircuits` table
  of the result lists every instance path of side A with its cell, its
  devices on both sides and the differences below it.
