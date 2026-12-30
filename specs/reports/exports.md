# Exports

> Status: Implemented
> Related: [CLI batch mode](../cli/nvn-command.md#batch-mode-nvn-compare), [filtering](../filtering/overview.md#exports)

Three formats, available from the UI (*Export report* menu, *Export CSV*
buttons) and from batch mode.

## Common rules

- **REQ-EXP-001** Every export MUST be usable offline and self-contained: no
  external URL, font or script.
- Every export records: nvn version, date (omitted in batch mode unless
  `--timestamps`), input files (path, size, modification time, SHA-256),
  dialects, top cells, effective options and their origin (preset, file,
  flags), scope exclusions, waivers file, resources used (workers, memory
  limit and their source), and the view query when the export is filtered.
- Default file name: `nvn-<A stem>-vs-<B stem>-<YYYYMMDD-HHMM>.<ext>`.

## HTML report

- One `.html` file with inline CSS, inline JavaScript and subsetted WOFF2
  fonts; uses the [design tokens](../ui/design-tokens.md).
- Sections: run header and summary pill; stat cards; diagnostics summary;
  Devices (differences only by default; *include identical* option);
  Capacitance (pairs outside tolerance); Net mapping (unmatched and
  auto-mapped counts, unmatched list); Subcircuits; Settings (simulator
  options and global parameters that differ, *include identical* option);
  waivers (applied, stale);
  scope exclusions.
- Light interactivity: sortable tables, a text filter per table, collapsible
  sections. No server needed.
- Size guard: tables are capped at 50,000 rows each; the report states the cap
  and points to CSV/JSON for the full data.

## CSV

- One file per view (`devices.csv`, `capacitance.csv`, `nets.csv`,
  `subcircuits.csv`, `settings.csv`); RFC 4180, UTF-8, header row, `.` decimal separator,
  numbers in SI units without suffix.

| File | Columns |
| --- | --- |
| `devices.csv` | `status, underlying_status, kind, model_a, model_b, path_a, path_b, nets_a, nets_b, changed, delta_max, summary, waived, method, merged_a, merged_b, source_a, source_b, model_changed, modelcard, group` (+ `<param>_a, <param>_b` for parameters requested with `--csv-params w,l,nf`) |
| `capacitance.csv` | `net_a1, net_a2, net_b1, net_b2, c_a, c_b, count_a, count_b, delta, outside, unmatched, waived, factor` |
| `nets.csv` | `net_a, net_b, method, port, global, ground, pins_a, pins_b, ctotal_a, ctotal_b, aliases_a, rtotal_a, rtotal_b, rcount_a, rcount_b, r_outside, r_waived, group` |
| `subcircuits.csv` | `cell_a, cell_b, path, status, devices_a, devices_b, differences` |
| `settings.csv` | `kind, name_a, name_b, status, underlying_status, value_a, value_b, flag_a, flag_b, delta, ignored, waived, source_a, source_b, overridden_a, overridden_b` |

## Library mode

A [library comparison](../comparison/model-libraries.md) exports:

- HTML: run header and summary; changed section parameters per section;
  the Sections matrix (items that differ); library rows that are not
  identical (grouped by item, *include identical* option); macro-model
  subcircuits; encrypted and Verilog-A digests; waivers; diagnostics.
- CSV:

  | File | Columns |
  | --- | --- |
  | `sections.csv` | `section_a, section_b, status, params_changed, models_a, models_b, differences` |
  | `models.csv` | `section_a, section_b, kind, name_a, name_b, family, range_a, range_b, ordinal, status, underlying_status, type_a, type_b, structural, changed, delta_max, summary, waived, source_a, source_b` |
  | `model-params.csv` | `section_a, section_b, kind, name_a, name_b, param, expr_a, value_a, expr_b, value_b, delta, equal, expr_changed, ignored` (one row per differing parameter of the exported rows) |

- JSON: the same document with `"mode": "libraries"` and a `library`
  object (sections, rows with their parameters, coverage of families);
  device, net and capacitance arrays hold only macro-model results.
- Implementation notes (1.2 step 4): `devices` holds the device rows of
  the macro-model cells, each with its `section`; nets and capacitance
  stay empty. `models.csv` also lists the `subckt`, `encrypted` and
  `ahdl` rows (`summary` carries their result).
- Implementation notes (1.2 step 5): the HTML report of a library run
  replaces the device tables with *Section parameters changed*,
  *Sections* (matrix glyphs `=`, `≠`, `A`, `B`, `~` for waived), *Models*
  (grouped by item, identical items behind the *include identical*
  toggle), *Macro-model subcircuits* and the digests; the side line shows
  sections, models and subcircuits. `--view` (and the export query of
  the UI) filters library rows with the Models query fields; the report
  then lists the matching rows. The UI's *Export CSV* gives `models.csv`
  on the Models tab (without a status clause, the unwaived differences
  the tab shows), `models.csv` restricted to `kind:subckt` on the
  Subcircuits tab of a library run, and `sections.csv` on the Sections
  tab.

## JSON

- One document with `"schema": "nvn.result/1"`: inputs, options, summary,
  diagnostics, all device pairs (identical included), net pairs, capacitance
  pairs (with contributing element references), subcircuits, settings,
  waivers.
- A JSON Schema is shipped in `docs/schema/nvn.result-1.json`; `mode` and
  `library` are optional members added for library comparisons.
- Ordering is deterministic ([REQ-CLI-006](../cli/nvn-command.md#batch-mode-nvn-compare)).

### JSON detail

`nvn compare --json-detail LEVEL` bounds the document
([REQ-CLI-024](../cli/nvn-command.md#batch-mode-nvn-compare)); the
export of the UI is always the full document.

| Level | Rows written | Also left out |
| --- | --- | --- |
| `all` (default) | Every row; with `--view`, only the device rows (library mode: the library rows) the query matches. | — |
| `differences` | Device and library rows whose `status` is not `identical` (waived rows included); nets unpaired on a side or whose resistance is outside tolerance or waived; capacitance pairs outside tolerance, new, removed, unmatched or waived; subcircuits with differences or different device counts; cells that are not `identical`; settings rows that are not `identical` (waived and ignored rows included). `--view` also applies. | — |
| `summary` | None: every row list is empty. | `options` and `run`; the input files other than the first `--max-diagnostics` entry files of each side; the diagnostics after the first `--max-diagnostics` (default 20, `0` keeps all); diagnostic messages are cut to 200 bytes, ending with `…`. |

- A reduced document (a level other than `all`, or `--view`) has
  `omitted`, with the number of rows left out per list (`devices`,
  `nets`, `capacitance`, `subcircuits`, `cells`, `library_rows`,
  `settings`), of
  `diagnostics` and of input `files`; zero counts are not written. A level other than `all`
  is written as `detail`.
- Rows keep their `id`, so that a reduced document addresses the same
  rows as the full one. `summary` (the counts) is always the summary of
  the whole comparison, whatever the level and the view.
- `--json-detail` without `--json` is a usage error.
- Before 1.5, `--view` filtered only the CSV files and the HTML report;
  it now also filters the rows of the JSON document (release note).
- The document stays `nvn.result/1`: `detail`, `omitted` and `options`
  are optional members. With `--json -` and
  `--json-detail summary` the standard output is one line whose size
  does not grow with the inputs.

### Settings

- **REQ-EXP-002** In netlist mode the JSON document MUST hold the
  `settings` list of [settings rows](../comparison/options-and-parameters.md#settings-row)
  and the `settings` member of `summary`; the CSV export
  `settings.csv` and the HTML report's *Settings* section MUST give the
  same rows. Locations are `file:line:col` indexing the side's `inputs`
  files, as for devices.
- `settings` is an optional member of `nvn.result/1`: a document written
  before 1.6 stays valid, and the shipped JSON Schema describes it.
- `--view QUERY` filters device rows only (and library rows); it never
  filters settings rows, whose number is small.

## Implementation notes (M4)

`nvn compare --json` writes the JSON document: compact (one line), with
`schema`, `version`, `inputs` (per side: files with path, dialect, size,
entry flag and read mode; top cell and the rule that chose it), the
effective `options`, `summary` (topology, differences, device counts per
status and method, net counts, capacitance cards, matching statistics,
and per side the elaboration, normalisation, reduction and folding
counts), `diagnostics`, `devices`, `nets`, `capacitance`,
`subcircuits` and, in per-subcircuit mode, `cells` (one row per cell pair:
`cell_a`, `cell_b`, `status`, `differences`, `devices_a/b`,
`instances_a/b`, `mapped`). Parameter values are numbers in SI units when numeric,
the text as written otherwise; locations are `file:line:col` where `file`
indexes the side's `inputs` files, as in `nvn parse --json`; terminals are
listed only for rows that are not identical. Device rows are ordered by
side-A device, then side-B-only devices; `id` is the row index. Since M7 the
document also has the waiver file and states and the `waived` and
`waived_by` fields of rows. The other fields
are described in the M7 notes below.

## Implementation notes (M7)

- `internal/export` writes the CSV tables and the HTML report; the JSON
  document is the result. Every export records the SHA-256 of each
  input file (hashed one file per task, in parallel) and, under `run`,
  the layer that set each option (`option_origins`, nvn compare only)
  and the view query. The date, file modification times and resources
  change from one run to the next: nvn compare writes them only with
  `--timestamps` (REQ-CLI-006); exports from the UI always have them.
  A session keeps the digests of unchanged files (same path, size and
  modification time) and does not hash for CSV; an export is written from
  a snapshot of the result, without holding the run while it streams.
- From the UI, an export is downloaded (`GET /runs/{run}/export`) or, in
  nvn's embedded window, written by the server at a path chosen in nvn's
  file browser (`POST /runs/{run}/export`, 1.4): the same bytes, the
  default file name when a folder is given, and the absolute path in the
  answer ([REQ-UI-023](../cli/embedded-window.md#files-no-upload-or-download-in-the-window)).
- CSV: lists inside a cell are separated by `;` (`nets_a` as
  `role=net` in the canonical pin order, `changed`, `source_a` as
  `path:line`); booleans are `true`/`false`; parameter values are
  numbers in SI units, or the text as written. `nets.csv` has no
  `subnodes_b` column (sub-node names are not kept, see
  [DSPF](../parsing/dialects/dspf.md)); it has `ground` and
  `aliases_a`. `subcircuits.csv` lists cell pairs (empty `path`) in
  per-subcircuit mode, else the instance paths of side A (empty
  `cell_b`), with status `identical` or `differs`.
- `--view QUERY` keeps the device rows the query matches in
  `devices.csv` and the HTML report, with the rule of the Devices view:
  without a `status` clause only unwaived differences are kept (add
  `status:identical,mismatch,…` for others), exactly as the exports of
  the UI. The JSON document stays complete. An invalid query is a usage
  error.
- HTML report: one file of about 120 KB plus the rows, with the design
  tokens, the Latin subsets of Inter (400, 600) and JetBrains Mono (400)
  as WOFF2 data URLs and a small script; it makes no request. Sections
  are `<details>` (collapsible): Diagnostics (up to 200 listed),
  Devices (differences and waived rows, then identical pairs hidden
  behind *Include identical pairs*), Capacitance (pairs outside
  tolerance and waived ones), Net mapping (counts per method and the
  unmatched nets), Net resistance (nets whose total resistance is
  outside tolerance and waived ones, or why it was not compared), Subcircuits, Waivers, Scope exclusions, Input files
  (with digests, times and resources when recorded) and Options (with
  the layer that set each one). Every table sorts by column (click or
  Enter) and has a text filter; tables stop at 50,000 rows with a note.
- From the UI, *Export report* is a menu: *HTML report* (device rows of
  the current Devices query), *CSV (current view)* (the current tab's
  table; for Devices the rows of the current query, or the unwaived
  differences when it has no status clause; the other tables are
  exported whole) and *JSON (full result)*. Files are named
  `nvn-<A stem>-vs-<B stem>-<YYYYMMDD-HHMM>.<ext>`, CSV with
  `-<table>.csv`. The Capacitance footer's *Export CSV* downloads
  `capacitance.csv` (pairs without ground merging).
- The JSON Schema `docs/schema/nvn.result-1.json` (draft 2020-12) is
  generated from the Go types by `go run ./tools/genschema` (checked by
  `make lint`); it is in the release archive as `schema/`. Every field
  without `omitempty` is required, arrays, maps and pointers may be
  `null`, and no other property is allowed. The golden results of the
  compare tests are validated against it.
- Not yet: filtering the Capacitance, Net mapping and Subcircuits CSV by
  their view query.
