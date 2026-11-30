# Screen: Subcircuits tab

> Status: Draft
> Related: [hierarchy](../../comparison/hierarchy.md)
> Design reference: not designed; follows the Devices and Capacitance tabs.

Shows where differences are located in the hierarchy.

## Flatten mode

- A tree table of side A's hierarchy (or the virtual hierarchy of a flat side):
  each row is an instance path with its cell name.
- Columns: Instance path (indented, expand/collapse) · Cell (mono) ·
  Devices · Differences (with a small bar proportional to the count) · Status
  badge of the worst difference below it.
- Rows with zero differences are collapsed by default; *Show all* expands
  everything.
- Selecting a row opens the Devices tab filtered with `path:<instance path>`.

## Per-subcircuit mode

- One row per cell pair: Cell A · Cell B · Status (`Identical`,
  `N differences`, `A only`, `B only`, `Unused`) · Devices A / B ·
  Instances A / B.
- Selecting a row opens the Devices tab filtered with `cell:<name>`.
- Cells paired through `cell_map` show the mapping icon and tooltip.

## Common

- `QueryBox` with the Subcircuits fields ([query language](../../filtering/query-language.md#fields--subcircuits-view)).
- Footer: "Showing 38 cells · 12 with differences".

## Implementation notes (M6)

- Flatten mode only: per-subcircuit mode (REQ-CMP-021) is not implemented
  yet. The tree is the instance hierarchy of side A; when side A is flat,
  a virtual hierarchy is built from the prefixes of the device names
  (separators `.` and `/`). B-only devices are counted under the A node
  with the same path prefix.
- Siblings are ordered by differences, then path. The top row and rows
  with differences are expanded by default; *Show all* expands every row;
  a chevron toggles one row (`toggle=<path>` in the API). With a query,
  matching rows are listed flat in tree order.
- The *Instances* count of a row is its number of child instances. Each
  row carries the Devices query that selects it (`path:XI3`, or
  `path:"XI0/*"` under a `/` divider).
