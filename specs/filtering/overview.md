# Filtering overview

> Status: Draft
> Related: [query language](query-language.md), [pipeline](../comparison/pipeline.md),
> [Devices view](../ui/screens/devices.md), [Capacitance view](../ui/screens/capacitance.md)

Strong filtering is a core requirement: users must be able to isolate any
subset of devices, nets or differences by device name, hierarchy, type, model,
connected nets, parameter values and size of difference. nvn has **one query
language** used everywhere, and UI controls that are views on that language.

## Where filters apply

| Kind | When | Effect | Where it is set |
| --- | --- | --- | --- |
| **Scope filter** | Before matching | Excluded items are not compared at all. | Load screen → *Advanced* → *Exclude from comparison*; `--scope`; presets |
| **View filter** | After comparison | Rows are hidden, never re-classified. | Query box and facets of each results view; `--view` in batch mode |
| **Reclassification** | After comparison | Changes statuses (not a filter). | Tolerance slider, parameter chips, waivers |

### Scope filters

- A scope filter is a list of exclusion queries evaluated **per side** on
  cells, devices and nets before matching. Only pre-comparison fields are
  allowed (no `status`, `delta`…); `side:a` / `side:b` restricts a rule to one
  side.
- Examples:

  ```toml
  exclude = [
    "cell:decap* OR cell:filler*",       # drop instances of these cells
    "side:b name:*dummy*",               # drop dummies on the layout side
    "type:res r<0.1",                    # ignore tiny resistors
    "path:XI_testmux",                   # ignore a whole sub-block
  ]
  ```

- **REQ-FLT-001** Excluded items MUST be counted and listed per rule in the
  run summary, so that a scope filter never hides differences silently.

### View filters

- Every results view (Devices, Capacitance, Net mapping, Subcircuits) has its
  own query box and facets, because the fields differ.
- **REQ-FLT-002** Facets and the query box MUST stay in sync both ways:
  ticking a facet value rewrites the corresponding clause of the query;
  editing the query updates the facets. The query text is the single source of
  truth.
- **REQ-FLT-003** Facet counts MUST reflect the current query with the facet's
  own clause removed (standard faceted search), and update with every change.
- Filters are evaluated on the server ([performance](../architecture/performance.md)).
- When the Devices query has no `status` clause, the view lists unwaived
  differences (`conn`, `mismatch`, `a-only`, `b-only`), the default
  selection of the Status facet; ticking *Identical* writes an explicit
  `status:` clause. The response says when this default applies.
- A facet owns the top-level clauses on its field: ticking a value
  replaces them with one `field:v1,v2` clause; when the query has a
  top-level `OR`, it is wrapped in parentheses first.

## Facets per view

| View | Facets |
| --- | --- |
| Devices | Status, Device type, Model (top 20 + search), Hierarchy (top-level instance paths), Changed parameter, Pairing method |
| Capacitance | Outside tolerance, Ground pairs, Net (top 20 + search) |
| Net mapping | Pairing method, Port / global / internal |
| Subcircuits | Status |
| Models (library mode) | Status, Kind, Section, Device type, Changed parameter |

The *Parameters* chips and the *Tolerance* slider of the Devices view are
**reclassification** controls (they change which parameters are compared and
the tolerance), not filters; they are visually grouped with the facets as in
the design.

## Saved filters

- A query can be saved with a name (*Save filter…*). Saved filters live in the
  config file and appear in a *Saved filters* menu next to the query box.
- Built-in examples are shipped and can be deleted:

  | Name | Query |
  | --- | --- |
  | Size changes > 5 % | `status:mismatch delta>5%` |
  | Missing transistors | `status:a-only type:mos` |
  | Extra devices in B | `status:b-only` |
  | W-only changes | `changed:w -changed:l,nf,m` |
  | Gate on word lines | `pin.g:WL*` |

### Implementation notes (M7)

- A *Saved filters* button next to the query box of Devices, Capacitance,
  Net mapping and Subcircuits lists the filters of the view (a click
  applies the query) and *Save current filter…* (a name; replacing a
  filter of that name asks first). Filters are `[[saved_filter]]` of the
  user config with `view` = `devices`, `capacitance`, `nets` or
  `subcircuits`; queries are checked against the view's fields (any
  parameter name is accepted for Devices).
- The built-in filters are listed unless hidden: deleting or renaming
  one adds `"view/name"` to `hidden_builtin_filters` in the user config;
  a user filter of the same name replaces it. *Restore built-in filters*
  (Settings) removes the key.

## Navigation state

- **REQ-FLT-004** The active tab, its query, sort and selected row MUST be
  encoded in the URL fragment, so that browser back/forward works and a view
  can be reopened by URL during the session.
- Cross-links apply filters: clicking a net in the device panel opens *Net
  mapping* with `net:"BL"`; clicking a capacitor in an expanded capacitance row
  opens *Devices* with `name:"c_1184"`.

## Exports

Exports use the current view filter by default ("Export filtered rows" /
"Export all rows" choice) and record the query in the report header
([exports](../reports/exports.md)). M7 implements the filtered export of
the Devices rows; all rows are in the JSON result and in `nvn compare
--csv` (the choice in the menu is not there yet).

## Exploring one side

Before comparing, each side card offers *Browse devices*: a Devices view over
that side alone, with the same query language (side-specific fields only).
This supports investigation without a second netlist.

M7: *Browse devices* opens a drawer with a query box (the fields of scope
filters, with completion), a table (instance, type, model, nets,
parameters, `file:line`) sorted by instance, type or model, and pages of
`page_size` rows. The side is elaborated and normalised as a comparison
reads it (positional R/C/L values are named, parameters canonical), before
scope filters and reduction, on the first request; the result is kept
until the side changes (`GET /sides/{a|b}/devices`).

## Implementation notes (M5)

Devices view facets: Status, Device type, Model, Hierarchy (first path
component of A or B, one level) and Pairing method; *Changed parameter*,
hierarchy expansion, saved filters and *Browse devices* come with M7. URL
state (REQ-FLT-004) is implemented since M6. Capacitance facets are
counted by the API (`outside`, `ground`, `net`) but the tab shows the
*Only outside tolerance* checkbox instead of a facet list; Net mapping
shows the method facet as a segmented control. Scope filters remove devices of either side
after normalisation (stage 4), evaluated in parallel over fixed shards of
devices (the result does not depend on the number of workers); the run summary lists, per rule, the
number of devices excluded on each side and the first 20 paths. They are
set with `--scope` (repeatable), the `exclude` option (`--set
exclude=Q1;Q2`) and the Load screen's *Advanced* section.
