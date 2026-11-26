# Exports

> Status: Draft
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
  auto-mapped counts, unmatched list); Subcircuits; waivers (applied, stale);
  scope exclusions.
- Light interactivity: sortable tables, a text filter per table, collapsible
  sections. No server needed.
- Size guard: tables are capped at 50,000 rows each; the report states the cap
  and points to CSV/JSON for the full data.

## CSV

- One file per view (`devices.csv`, `capacitance.csv`, `nets.csv`,
  `subcircuits.csv`); RFC 4180, UTF-8, header row, `.` decimal separator,
  numbers in SI units without suffix.

| File | Columns |
| --- | --- |
| `devices.csv` | `status, underlying_status, kind, model_a, model_b, path_a, path_b, nets_a, nets_b, changed, delta_max, summary, waived, method, merged_a, merged_b, source_a, source_b` (+ `<param>_a, <param>_b` for parameters requested with `--csv-params w,l,nf`) |
| `capacitance.csv` | `net_a1, net_a2, net_b1, net_b2, c_a, c_b, count_a, count_b, delta, outside, unmatched` |
| `nets.csv` | `net_a, net_b, method, port, global, pins_a, pins_b, subnodes_b, ctotal_a, ctotal_b` |
| `subcircuits.csv` | `cell_a, cell_b, path, status, devices_a, devices_b, differences` |

## JSON

- One document with `"schema": "nvn.result/1"`: inputs, options, summary,
  diagnostics, all device pairs (identical included), net pairs, capacitance
  pairs (with contributing element references), subcircuits, waivers.
- A JSON Schema is shipped in `docs/schema/nvn.result-1.json`.
- Ordering is deterministic ([REQ-CLI-006](../cli/nvn-command.md#batch-mode-nvn-compare)).
