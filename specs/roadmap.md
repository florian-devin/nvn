# Roadmap

> Status: Draft
> Related: [vision](product/vision.md), [requirements](product/requirements.md), [CONTRIBUTING](../CONTRIBUTING.md)

Each milestone is delivered as a series of small pull requests from short-lived
branches (`spec/…`, `feat/…`, `chore/…`). A milestone is done when its exit
criteria pass in CI.

| # | Milestone | Main branches | Exit criteria |
| --- | --- | --- | --- |
| M0 | **Specification** | (current pull request) | This spec reviewed and merged; ADRs 0002–0006 accepted or replaced. |
| M1 | **Skeleton** | `chore/go-module`, `chore/ci`, `feat/cli-server`, `feat/web-shell` | `nvn` starts the server, opens Firefox on the token URL, serves an embedded UI shell with design tokens and fonts; security checks (REQ-GEN-010…015); offline checks in CI (REQ-GEN-007/008); release archive builds. |
| M2 | **SPICE family parsing** | `feat/lexer-spice`, `feat/values-expr`, `feat/includes`, `feat/parse-hspice`, `feat/parse-eldo`, `feat/parse-cdl` | IR for `spice`, `hspice`, `eldo`, `cdl`; includes and libraries; units and expressions; diagnostics; `nvn parse` with `--tree` and `--json`; parser golden tests. |
| M3 | **Spectre, DSPF, detection, folders** | `feat/parse-spectre`, `feat/parse-dspf`, `feat/detect`, `feat/folder-inputs` | All six dialects; per-file detection; folder discovery; Rosetta fixtures parse to equivalent IR. |
| M4 | **Comparison engine** | `feat/elab-flatten`, `feat/normalize`, `feat/reduce`, `feat/match`, `feat/diff`, `feat/capacitance` | `nvn compare` with JSON output; metamorphic properties pass; class M benchmark within target. |
| M5 | **Load screen and Devices view** | `feat/ui-load`, `feat/ui-results-shell`, `feat/ui-devices`, `feat/query` | Designed screens 1 and 2 implemented; query language with facets; detail panel; reclassification. |
| M6 | **Other views** | `feat/ui-capacitance`, `feat/ui-net-mapping`, `feat/ui-subcircuits`, `feat/ui-source` | Designed screen 3 and the remaining tabs; cross-links; URL state. |
| M7 | **Presets, waivers, exports** | `feat/presets`, `feat/waivers`, `feat/exports`, `feat/batch` | Config layers, presets, saved filters, waivers, HTML/CSV/JSON, batch exit codes. |
| M8 | **Hardening and 1.0** | `chore/perf`, `docs/user-guide`, `chore/release` | Class L benchmark; fuzzing clean for a week; user guide embedded at `/docs`; man page and completions; 1.0 release. |

## After 1.0 (candidates)

- Manual pairing of devices in the UI ("pair these two").
- Light theme.
- SPEF input.
- Netlist anonymiser (`nvn anonymize`) to share bug reports without
  proprietary names.
- Series MOS stack merging; per-net resistance comparison.
