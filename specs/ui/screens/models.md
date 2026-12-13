# Screen: Models and Sections tabs (library comparison)

> Status: Draft
> Related: [model library comparison](../../comparison/model-libraries.md), [results shell](results-shell.md),
> [Devices](devices.md), [query language](../../filtering/query-language.md#fields--models-view)
> Design reference: not designed; follows the Devices and Capacitance tabs.

In library mode the results shell shows these tabs instead of Devices,
Capacitance and Net mapping:

| Tab | Count shown |
| --- | --- |
| Models (default) | unwaived differences (grouped rows) |
| Sections | sections with differences |
| Subcircuits | macro-model cells with differences (only when there are cells) |
| Side-by-side source | — |

- **REQ-UI-012** In library mode the results shell MUST show the Models
  and Sections tabs, hide the tabs that need a circuit, and keep the
  shared header, run line, stale banner, export menu and job overlay of
  the [results shell](results-shell.md).

## Stat cards

| Card | Value | Sub text | Click applies |
| --- | --- | --- | --- |
| Identical models (accent dot) | `4,812 / 4,830` + progress bar | — | `kind:model status:identical` |
| Parameter changes (violet square) | `14` | "outside ±0.5 %" | `kind:model status:mismatch -structural:true` |
| Structural changes *(shown only when > 0)* (amber) | `1` | "type, level or version" | `structural:true` |
| Only in A (A letter) | `3` | "models, bins or cells" | `status:a-only` |
| Only in B (B letter) | `5` | "models, bins or cells" | `status:b-only` |
| Sections (section icon) | `9 / 10 paired` | "2 corner parameters changed" | opens Sections tab |

## Models tab

- Filter rail (`FacetGroup`s) with facets: Status, Kind (`section`,
  `model`, `family`, `param`, `subckt`, `encrypted`, `ahdl`; every kind
  but `section` checked by default, since sections have their own tab),
  Section, Device type, Changed parameter.
  The *Tolerance* slider and *Parameters* chips are the reclassification
  controls of the Devices view, with the same behaviour.
- `QueryBox` with the Models fields.
- A segmented *Group by*: **Item** (default) / **Item × section**. Grouped
  rows have an expand chevron showing one child row per section where the
  item is not identical.
- Table columns: Status badge · Kind · Name (mono; a bin shows its family
  and range, `nch L [1u, 5u) × W [100n, 10u)` or `nch L [16n, 20n) × NFIN [2, 8)`) · Section (grouped: "ff, ss
  (2 of 10)") · Type · Summary · Δ max. Default sort: status, then Δ max
  descending.
- Footer: "Showing 22 items · 14 models changed in 2 sections".

### Detail panel

- Header: kind, name, status badge, sections, *Mark as expected*.
- Structural fields first (type, level, version) with A and B values.
- `ParamTable` with expression columns: Parameter · A expression · A value · B expression ·
  B value · Δ. Differing rows first; `expr_changed` rows carry a small
  *expression changed* tag; ignored parameters are struck through. A
  toggle shows identical parameters.
- For a bin: its range on each side and the paired bin names
  (`nch.2 ↔ nch.3`). For a family: a `CoverageSketch` per side
  with the areas covered by one side only hatched (pattern, not only
  colour — REQ-UI-003), and the list of bins of each side.
- For a section parameter: the model parameters it moves, as links that
  filter the table (`section:ff vth0` …).
- For a cell: ports of each side and a link that opens the Devices view
  with `section:<s> cell:<name>`.
- Source references (file:line on each side) open the Source tab.

## Sections tab

- A `StatusMatrix`: one row per item that differs in at least one section (grouped
  like the Models tab), one column per section pair (`tt`, `ff`, `ss`, …;
  mapped pairs show `tt ↔ typical`; one-sided sections last, with their
  side letter). Each cell shows a status glyph and colour (`=`, `≠`, `A`,
  `B`, waived), with the Δ max in its tooltip.
- Column header: section name and its count of differences; clicking it
  filters the Models tab with `section:<name>`.
- Clicking a cell opens the detail panel of that item in that section.
- Above the matrix: the list of section parameters that changed, per
  section, since they usually explain the column.

## Load screen in library mode

- When `compare_mode = auto` detects two libraries, or the user sets the
  *Compare as model libraries* switch *(added; in the Advanced section in
  netlist mode)*, the title reads "Compare two model libraries" and the
  primary action *Compare libraries →*.
- Side cards show *sections / models / subcircuits* instead of *devices /
  nets / subcircuits*, and a *Sections* list (name, models, parameters).
- The options card shows three columns: **Sections** — a two-column
  mapping table A ↔ B pre-filled by name, editable (`section_map`), with
  checkboxes to leave sections out (`sections`); **Models** — *Model map*,
  *Bin range parameters* chips (`bin_range_params`), switch *Compare
  section parameters* (`compare_section_params`); **Parameters** — the
  same controls as in netlist mode.

## Implementation notes (1.2 step 5)

- **Detection on the Load screen.** The screen reads
  `GET /sides/{a|b}/sections` for each loaded side; library mode applies
  when `compare_mode` is `libraries`, or is `auto` and both sides are
  libraries. The *Compare as model libraries* switch is in the Advanced
  section in both modes and sets `compare_mode` to `libraries` or
  `netlists`. In library mode the side card hides the top cell selector
  and *Browse devices*; its Sections list shows each section's models and
  parameters.
- **Section mapping.** Each A section row has a *Compare* checkbox
  (`sections`; all checked is the empty list) and a B select pre-filled
  with the B section of the same name. Choosing another B section writes
  `section_map`; choosing the same name removes the entry. A section with
  no partner in B shows "— not in B —", which cannot be chosen:
  `section_map` pairs sections and does not unpair them (the checkbox
  leaves a section out). B sections that no A section pairs with are
  listed below. `sections`, `section_map` and `model_map` are always sent
  and returned, so an empty list or map overrides a preset or command
  line value.
  *Model map* is a text area of `A = B` lines; an empty *Bin range
  parameters* list keeps the preset's value.
- **Models tab.** Rows come from `GET /runs/{run}/library/rows`:
  `group=item` (default) or `group=none` (*Item × section*). A grouped
  row with more than one per-section row has a chevron that lists the
  non-identical children (`parent=`). Selection (`sel` in the fragment) is
  a per-section row; a grouped row selects its worst row. The *Kind* facet
  checks every kind but `section` when the query has no `kind` clause.
  Saved filters are not offered on the Models tab yet.
- **Subcircuits tab** of a library run is the Models view fixed to
  `kind:subckt`.
- **Detail panel.** The parameter table shows, per side, the value with
  the expression as written below it (rather than separate expression
  columns, so that it fits the panel width); structural fields come first
  in their own table, identical parameters behind a toggle. A model or
  bin whose card parameters differ (not a structural pair) offers *Mark
  as expected* per differing parameter (a value-locked waiver of that
  parameter, `param` in the request) and for the whole row (one waiver
  per changed parameter not yet waived); any other row is marked whole.
  The server refuses a `param` on other rows, and a row or parameter
  that an applied waiver already covers. The section chips
  switch between the per-section rows of the item. A moved model
  parameter links to the Models table filtered by
  `section:<s> name:<model>` (a bin by its own name) with that row
  selected. The coverage sketch
  uses a log scale when an axis spans more than a factor 20; open upper
  bounds are drawn to the edge. A cell shows its ports; the link to a
  Devices view of the cell is not offered, since library mode has no
  Devices tab.
- **Sections tab.** The matrix comes from `GET /runs/{run}/library/matrix`
  (500 items per page, *Show more*); a column header opens the Models tab
  with `section:<A section>` (the B section for a B-only column).
- **Tests.** End-to-end scenario 9 (`web/e2e/library.spec.ts`) and unit
  tests of the Load screen pieces (`web/src/screens/load/library.test.tsx`).
