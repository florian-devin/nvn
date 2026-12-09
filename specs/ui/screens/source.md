# Screen: Side-by-side source tab

> Status: Draft
> Related: [IR source locations](../../parsing/intermediate-representation.md), [HTTP API](../../api/http-api.md)
> Design reference: tab present in the design, content not designed.

Shows the netlist text of A and B next to each other, linked to the selected
device pair.

## Layout

- Two `CodeView` panes, A on the left, B on the right, each with:
  - a file selector listing the side's files in include-tree order (entry file
    first), with the dialect;
  - line numbers, dialect-aware syntax highlighting (comments, dot commands /
    keywords, element names, nets, parameter names, numbers, strings);
  - *Go to line* field and in-pane *Find* (`Ctrl+F` inside a focused pane).
- A toolbar above the panes: selected pair `MN12 ↔ XI3.M0`, *Previous
  difference* / *Next difference* (following the Devices tab's current filter
  and sort), *Sync scroll* toggle.

## Behaviour

- Selecting a pair (here or in another tab) opens the files that contain its
  origin elements and scrolls both panes to them. All lines of a multi-line
  statement (continuations) are highlighted; differing parameter values get
  the mismatch highlight.
- For merged devices, every origin element is highlighted, and the toolbar
  shows "1 of 2" navigation.
- For flattened devices, the highlighted line is the element inside the
  subcircuit definition; the instance path is shown in the toolbar.
- *Used hierarchy only* (toolbar check box, on by default): the
  subcircuit definitions that the top cell of the side does not reach,
  directly or through other cells, are folded, so that a pane shows only
  the hierarchy used from the top cell chosen on the Load screen (or
  found automatically). Each fold is one row, "⋯ subckt spare3: not used
  from the top cell (12 lines)"; consecutive unused definitions that only
  blank or comment lines separate fold into one row ("⋯ 30 subckts
  spare0 … spare29: …"). Clicking a fold shows its lines. A fold that
  holds the selected statement (in the file shown), a *Find* match or the
  line asked with *Go to line* opens by itself, and the pane scrolls to
  that line. Nothing
  is folded when every cell is compared (no top cell, REQ-CMP-022).
- **REQ-UI-010** Files of any size MUST open quickly: lines are fetched by
  range from the server and rendered virtually; the client never loads a
  whole file.

## Implementation notes (M6)

- Each pane fetches blocks of 200 lines around the visible range (plus 40
  lines of overscan) and renders only those lines (REQ-UI-010,
  REQ-GEN-024). The highlighted statement is the origin line and the
  continuation lines after it (`+` lines; Spectre: lines after a trailing
  backslash).
- The view state is the selected pair (`sel`), the origin index (`o`) and,
  when a file or line was chosen explicitly, `fa`/`la` and `fb`/`lb`.
- *Previous / Next difference* follow the Devices tab's current query and
  sort, differences only (a query with a `status` clause gets
  `-status:identical`). Pages of 1,000 rows are read until the selected
  row and its neighbour are found; the walk wraps at both ends.
- *Sync scroll* moves the other pane by the same number of pixels; the
  scroll event this causes in the other pane is not passed back.
- *Find* searches on the server (`GET /source/{a|b}/{file}/find`),
  case-insensitive, from the line after the last match and wrapping once.

## Implementation notes (used hierarchy)

- `RunFile.unused` lists, per file, the line ranges (`from`, `to`, the
  `.ends` line included) of the top-level definitions the top cell does
  not reach (`elab.Unreached`: a walk over every element with a master,
  from the top cell or the implicit top level, each cell's elements in
  parallel shards). Definitions that another of the same name replaced
  (or that repeat one) are listed too. Ranges that only blank or
  comment lines (at most 20) separate are merged on the server; the gaps
  of a gzip file are not read. The list is worked out once per run.
- The pane maps rows to file lines through the folds (`lib/folds.ts`):
  only the lines of visible rows are fetched (REQ-UI-010).
