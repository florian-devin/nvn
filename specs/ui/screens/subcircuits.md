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
