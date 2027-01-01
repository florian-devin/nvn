# Roadmap

> Status: Draft
> Related: [vision](product/vision.md), [requirements](product/requirements.md), [CONTRIBUTING](../CONTRIBUTING.md)

Each milestone is delivered as a series of small pull requests from short-lived
branches (`spec/…`, `feat/…`, `chore/…`). A milestone is done when its exit
criteria pass in CI.

| # | Milestone | Main branches | Exit criteria |
| --- | --- | --- | --- |
| M0 | **Specification** | (current pull request) | This spec reviewed and merged; ADRs 0001–0007 accepted. |
| M1 | **Skeleton** | `chore/go-module`, `chore/ci`, `feat/resources`, `feat/cli-server`, `feat/web-shell` | CPU and memory allocation detected (LSF, cgroups, affinity) and reported; `nvn` starts the server, opens Firefox on the token URL, serves an embedded UI shell with design tokens and fonts; security checks (REQ-GEN-010…015); offline checks in CI (REQ-GEN-007/008); release archive builds. |
| M2 | **SPICE family parsing** | `feat/chunked-reader`, `feat/lexer-spice`, `feat/values-expr`, `feat/includes`, `feat/parse-hspice`, `feat/parse-eldo`, `feat/parse-cdl` | IR for `spice`, `hspice`, `eldo`, `cdl`; includes and libraries; units and expressions; diagnostics; `nvn parse` with `--tree` and `--json`; parser golden tests, also with 64-byte chunks; open-source corpus smoke tests. |
| M3 | **Spectre, DSPF, detection, folders, streaming reduction** | `feat/parse-spectre`, `feat/parse-dspf`, `feat/detect`, `feat/folder-inputs`, `feat/streaming-reduction` | All six dialects; per-file detection; folder discovery; parasitics folded and aggregated while parsing; Rosetta fixtures parse to equivalent IR; flat-memory scaling test passes. |
| M4 | **Comparison engine** | `feat/elab-flatten`, `feat/normalize`, `feat/reduce`, `feat/match`, `feat/diff`, `feat/capacitance` | `nvn compare` with JSON output; metamorphic properties pass; class M benchmark within target. |
| M5 | **Load screen and Devices view** | `feat/ui-load`, `feat/ui-results-shell`, `feat/ui-devices`, `feat/query` | Designed screens 1 and 2 implemented; query language with facets; detail panel; reclassification. |
| M6 | **Other views** | `feat/ui-capacitance`, `feat/ui-net-mapping`, `feat/ui-subcircuits`, `feat/ui-source` | Designed screen 3 and the remaining tabs; cross-links; URL state. |
| M7 | **Presets, waivers, exports** | `feat/presets`, `feat/waivers`, `feat/exports`, `feat/batch` | Config layers, presets, saved filters, waivers, HTML/CSV/JSON, batch exit codes. |
| M8 | **Hardening and 1.0** | `chore/perf`, `docs/user-guide`, `chore/release` | Class L benchmark; scaling tests up to 2 GB with the XL extrapolation within targets; fuzzing clean for a week; user guide embedded at `/docs`; man page and completions; 1.0 release. |

## Notes on delivered milestones

- **M2**: REQ-CLI-002 (inputs start loading as soon as `nvn` starts) moved
  to M5, where the load screen can show parsing progress. Single-worker
  parsing throughput is about 28 MB/s on the reference benchmark
  (`go test ./internal/parse -bench ParseFlat`); the 50 MB/s target of
  REQ-GEN-020 is part of M8 (`chore/perf`). Dialect detection was
  implemented early for the SPICE family; M3 completes it.
- **M3**: delivered on one branch instead of the five planned ones. The
  flat-memory scaling test covers parasitic density growth; the check
  against the memory model when the design grows needs elaborated designs
  and moves to M4. The memory pre-check (REQ-GEN-035) is implemented; its
  ±25 % accuracy check needs class M and L inputs (M8). An 84 MB DSPF of
  the `tools/gennetlist` family parses in 2.4 s with one worker (35 MB/s)
  and 1.1 s with four.

- **M4**: delivered on one branch. `nvn compare` runs elaboration,
  normalisation, reduction, matching, parameter diff and capacitance and
  writes the result as JSON; the metamorphic properties of
  [testing](quality/testing.md#metamorphic-properties) pass, and the
  Rosetta schematic files compare as identical in every dialect pair.
  Class M benchmark (`NVN_BENCH_CELLS=250000 go test ./internal/compare
  -bench Compare -benchtime 1x`: a 500 k-device schematic against its
  200 MB DSPF extraction): 27 s with 4 workers, of which parsing 15.6 s,
  elaboration 3.2 s, matching 1.8 s; 36 s end to end with the 600 MB JSON
  result. Moved: per-subcircuit mode (REQ-CMP-021) and the virtual
  hierarchy of flat sides to M6 with the Subcircuits view; scope filters
  (REQ-FLT-001) to M5 with the query language; stage progress for jobs
  (REQ-GEN-025) to M5; presets beyond the four built-in ones, option
  files, waivers, HTML and CSV reports to M7; the design-growth memory
  check, parallel efficiency and linear-time fits (REQ-GEN-022, -027,
  -028) and parallel matching (REQ-GEN-037) to M8. Device classification
  and capacitance rows run in parallel over fixed shards; the remaining
  sequential parts of those stages are linear passes (counting, per-net
  totals, the B-pair lookup).
- **M5**: delivered on one branch. `internal/query` implements the query
  language; scope filters run as stage 4 (REQ-FLT-001); `internal/session`
  holds sides, jobs with progress events and cancellation, runs and the
  device store behind the HTTP API; `nvn` loads its inputs at once and
  `--run` compares them. The UI implements the Load & configure screen,
  the results shell and the Devices tab with facets, reclassification and
  the detail panel. A 1 M-row device result is filtered, sorted and paged
  with five facets in 70–170 ms on 4 workers (`go test ./internal/session
  -run StoreMillionRows -v`). Moved: *Browse devices* (one side), source
  links, net links and the hierarchy facet expansion to M6 with the other
  views; *Save as preset*, the dedicated Advanced controls, HTML and CSV
  export and *Mark as expected* to M7; cancellation inside matching and
  elaboration (a comparison stops at the next stage boundary) to M8.

- **M6**: delivered on one branch: the Capacitance, Net mapping,
  Subcircuits (flatten mode, virtual hierarchy of a flat side) and
  Side-by-side source tabs, their API, cross-links between tabs and the
  URL state (REQ-FLT-004, REQ-UI-010), and the per-subcircuit mode
  (REQ-CMP-021) with the per-cell rows of the Subcircuits view, and the
  capacitance re-scan job (REQ-CMP-061), which reads the side twice.
  Moved: reading only the two nets' DSPF sections by byte range to M8
  (`chore/perf`); *Browse devices* and CSV export to M7.

- **M7**: delivered on one branch. `internal/toml` (a TOML 1.0 decoder of
  our own that keeps line numbers, ADR-0006) and `internal/config`
  implement the configuration layers (REQ-CFG-001, -002): user config,
  user presets (`nvn presets`, *Save as preset*, rename, delete, export,
  import), project options file (`./nvn.toml`, `--options`), `--config`,
  the state file (recent paths, last preset) and the origin tooltip of
  every Load screen option. The Settings dialog edits general settings,
  include paths, netlist rules, saved filters and presets in place,
  keeping comments. Saved filters (with the built-in ones) are offered
  next to every query box. `internal/waiver` applies waiver files (stage
  9, REQ-CMP-070, -071) in `nvn compare --waivers` and in the UI (*Mark
  as expected*, waivers panel). `internal/export` writes the CSV tables,
  the self-contained HTML report (REQ-EXP-001), the input digests and run
  information, and the JSON Schema of the result
  (`docs/schema/nvn.result-1.json`); `nvn compare` gains `--report`,
  `--csv`, `--csv-params`, `--view` and `--timestamps`, and the UI an
  *Export report* menu. *Browse devices* lists the devices of one side
  before comparing. Left for later: device type rules and workers in
  Settings, window preferences in the state file, filtering the
  Capacitance, Net mapping and Subcircuits CSV by their view query, net
  waiver targets, and settings that apply without restarting nvn.

- **M8**: delivered on one branch, with these results (numbers from a
  4-core development host):
  - Parsing (`chore/perf`): per-element map literals and lower-casing
    allocations removed, numbers converted without allocating, statement
    and chunk buffers recycled, parasitic elements parsed into scratch
    buffers. `BenchmarkParseDSPF` (64 MB of DSPF): 35 → 50–55 MB/s on one
    core (REQ-GEN-020 for extraction outputs; device-dense text stays at
    15–20 MB/s).
  - Cancellation inside elaboration and matching (REQ-GEN-025); the
    matching graph is built in parallel.
  - The capacitance re-scan of a DSPF side reads only the header and the
    pair's two net sections (REQ-CMP-061).
  - `TestScalingDesignGrowth` and the nightly workflow (fuzzing, class L
    benchmark, scaling, XL extrapolation). It showed that the memory
    model undercounted designed devices (300 B; about 2.7 KB measured for
    a whole comparison): the model and the memory pre-check were
    re-calibrated, and the XL budget is now about 100 GB per side.
  - User guide embedded at `/docs` and linked from the interface; man
    page and bash, zsh and tcsh completions generated from the option
    table and shipped in the release archives.
  - Not met, carried after 1.0: parallel efficiency (REQ-GEN-027, about
    30 % with 4 workers; the per-scope parasitic fold, netlist assembly,
    matching refinement and parts of classification are sequential, and
    REQ-GEN-037 stays Draft for refinement and the fold); reference-host
    runs of classes L and XL (REQ-GEN-021); the nightly design-growth run
    stops at 400 MB on hosted runners. "Fuzzing clean for a week" is
    judged from the nightly job once it has run for a week; the 1.0 tag
    is made after that.

## 1.1

- **No top cell** (REQ-CMP-022): a side whose subcircuits are not
  instantiated by a top cell (a cell library, flat cells) is compared cell
  by cell, every subcircuit with the one of the same name, automatically.
- Undefined parameters are warnings (`EXPR-W-UNDEFINED`), not errors;
  values that differ by a factor show their percentage (REQ-CMP-052);
  *Parameters* boxes on the Load screen (REQ-IN-013).
- Resizable drawers, detail panel, filter rail, source split and dialogs
  (REQ-UI-011).

## 1.2 — Model library comparison

Compare two SPICE model libraries
([model library comparison](comparison/model-libraries.md),
[ADR-0008](adr/0008-model-library-comparison.md)). One pull request per
step:

| Step | Branch | Content | Exit criteria |
| --- | --- | --- | --- |
| 1 | [#20](https://github.com/florian-devin/nvn/pull/20) | This specification, ADR-0008. | Reviewed and merged; ADR-0008 accepted. |
| 2 | `feat/lib-read` | Section enumeration, per-section reading over files parsed once, library detection (REQ-CMP-080, 081); `nvn parse --sections`; `tools/gennetlist -library`. | Parser golden cases; corpus libraries list their sections. |
| 3 | `feat/lib-compare` (done) | Section pairing, per-section evaluation, models, bins and coverage, section parameters, statuses and summary, reclassification (REQ-CMP-082…086, 089); `nvn compare --libraries` with JSON and CSV; library waivers. | Compare golden cases and library metamorphic properties pass; library Rosetta case gives zero differences. |
| 4 | `feat/lib-cells` (done) | Macro-model subcircuits, encrypted blocks and Verilog-A digests (REQ-CMP-087, 088). | Golden cases for each. |
| 5 | `feat/ui-models` (done) | API, Load screen in library mode, Models and Sections tabs, HTML report (REQ-UI-012). | End-to-end scenario 9 passes in Firefox. |
| 6 | `feat/model-card-flag` (done) | `model_changed` in netlist comparisons (REQ-CMP-090). | Golden case: same netlist, one card parameter changed. |

## 1.3 (v1.3.0, 2026-12-16)

Released on 2026-12-16 with: per-net resistance comparison and SPEF
input (below), series MOS stack merging (`merge_series_mos`,
REQ-CMP-034), manual device pairs (`device_map`, REQ-CMP-044…046) and the
`--max-differences`, `--max-diagnostics` and `--no-diagnostics` options
of `nvn compare`.

## Per-net resistance comparison

Delivered after 1.2 on one branch
([resistance per net](comparison/resistance.md), REQ-CMP-063…065): total
parasitic resistance per net streamed while folding, compared between
paired nets when both sides have parasitic resistance, with
`res_tolerance`, `res_abs_tolerance`, `res` waivers, the Net mapping
column, summary card and query fields, `nets.csv` columns and the HTML
report. Point-to-point resistance stays a candidate.

## SPEF input

Delivered after 1.2 on one branch ([SPEF](parsing/dialects/spef.md),
REQ-DIA-010…016): SPEF and gzipped SPEF files are detected and read in
parallel chunks (name map, units, `*D_NET` sections reduced like DSPF net
sections, coupling capacitors counted once, black-box instances built from
`*I` records). Gzipped DSPF files (`.dspf.gz`) are covered by tests.
Back-annotation of a SPEF file onto the netlist of the same cell stays a
candidate.

## 1.4 — Embedded window (v1.4.0, 2026-12-17)

Open the UI in nvn's own window, drawn by a Chromium engine (CEF) shipped
with nvn, on hosts with no browser installed; Firefox stays the fallback
([embedded window](cli/embedded-window.md),
[ADR-0009](adr/0009-embedded-chromium-window.md), REQ-CLI-010…023,
REQ-UI-021…023, REQ-API-002). Questions OQ-20…23 answered by the
product owner on 2026-12-15. Released as v1.4.0 on 2026-12-17; v1.4.1
(the same day) makes the window resizable, gives it the nvn icon and a
dark title bar.

| Step | Branch | Content | Exit criteria |
| --- | --- | --- | --- |
| 1 | `spec/embedded-window` (done) | This specification and ADR-0009. | Merged; ADR-0009 accepted. |
| 2 | `feat/ui-window-mode` (done) | `beforeunload` while a job runs; `client = "window"`: server-side file browser for every file input, server-side export, path form of `POST /presets/import` and `POST /presets/{name}/export` (REQ-UI-022, REQ-UI-023, REQ-API-002). | Suite green in Firefox and Chromium, also with the window mode forced. |
| 3 | `chore/cef-runtime` (done) | `third_party/cef/cef.lock`, Rocky Linux 8 build container, library bundling, `MANIFEST`, `ldd` and glibc checks on amd64 and arm64 (REQ-CLI-013, REQ-CLI-014). | Runtime check green in a bare Rocky Linux 8 container on both architectures. |
| 4 | `feat/window-helper` (done) | `cmd/nvn-window` (cgo, CEF C API, `cef` tag) and `nvn-window-subprocess` (C): protocol on fd 3, navigation, network switches, rendering, sandbox, test build tag (REQ-CLI-015…019, 022). | Helper tests green; release check refuses a debugging port. |
| 5 | `feat/window-launch` (done) | Runtime lookup, selection order and modes, options, config keys, private environment, lifecycle, terminal output, user guide and man page (REQ-CLI-010…012, 015, 020, 021, 023). | Go tests with a fake helper; window smoke tests green on both architectures. |
| 6 | `feat/window-release` (done) | Full and `nvn-cli` archives; end-to-end suite in the real window (Playwright over the `window_test` helper's debugging port); smoke tests for closing the window, other origins and a packet capture. | End-to-end suite in the real window green on both architectures; release archives checked. |

## 1.5 — AI agents (v1.5.0)

Make nvn efficient to drive from an AI agent: bounded machine-readable
output, targeted queries on a result, machine-readable errors and help,
job sizing, an agent skill shipped with nvn and an MCP server. Every
output is short by default and detailed on request, because an agent
pays for every byte it reads. Requested by the product owner on
2026-12-18. All seven steps are done (#41 to #47); #48 calibrated
`nvn estimate` on measurements, and #49 and #50 made partial pairing of
symmetric slices prefer equal names and defer ambiguous pairs. Released
as v1.5.0 on 2026-12-20.

| Step | Content | Exit criteria |
| --- | --- | --- |
| 1 | (done) `--json-detail summary\|differences\|all` for `nvn compare` and `nvn parse`; `--view` also filters the JSON (REQ-CLI-024; release note: behaviour change of `--view`). | Reduced documents follow the schema; summary of a few kilobytes. |
| 2 | (done) `nvn query`: paged rows and row details of a saved result, without comparing again. | Query tests on the golden results. |
| 3 | (done) Machine-readable errors and help: usage error codes, suggestions, `--error-format json`, help examples, `nvn help query`, `nvn help codes`, `nvn schema`, JSON for `version` and `presets`. | Tests of every new output. |
| 4 | (done) Agent ergonomics: no UI without a terminal, `--progress json`, banner on standard error, hints on frequent diagnostics. | Tests without a TTY. |
| 5 | (done) `nvn estimate`: memory, cores and an LSF line from the input sizes, without parsing (REQ-CLI-028). | Estimate checked against the scaling tests: the estimated peak stays above the measured peak. |
| 6 | (done) Agent skill shipped in `share/nvn/agents/` and embedded (`nvn help agents`, REQ-CLI-029). | Skill test (size, valid commands and topics); `tools/gendocs` writes it. |
| 7 | (done) `nvn mcp`: MCP server on standard input and output, tools running the commands in child processes, concurrent and cancellable (REQ-CLI-030). | End-to-end tests with a JSON-RPC test client. |

## 1.6 — Simulator options and global parameters (v1.6.0)

Read every simulator option and global parameter of a netlist, in every
dialect nvn reads (SPICE family and Spectre), list them for one netlist
and compare them between two netlists
([options and parameters](comparison/options-and-parameters.md)).
Requested by the product owner on 2026-12-20: "compare the options that
differ between two .cir as a native nvn feature". All six steps are done
(#52 to #57).

The release also contains work requested by the product owner on
2026-12-21 and 2026-12-22:

- a control for every comparison option, names that count by default and
  the full-height Capacitance tab (#58, REQ-UI-025, REQ-UI-026);
- capacitors compared per common factor (#59, REQ-CMP-066, REQ-PAR-025);
- parameter scopes of instances and nested definitions (#60, #61,
  REQ-PAR-022);
- nested definitions and one-sided cells that hold only parasitics in
  cell-by-cell comparisons (#62, #63, REQ-CMP-021, REQ-CMP-022).

Changes to the results and exit codes of existing comparisons are listed
in the [release note](../docs/release/notes/v1.6.0.md#before-you-upgrade).

| Step | Branch | Content | Exit criteria |
| --- | --- | --- | --- |
| 1 | `claude/project-thread-k2a5ti` (done) | This specification. | Reviewed and merged. |
| 2 | `feat/parse-options` (done) | `OptionDefs` in the IR for SPICE (flags, `.temp`) and Spectre option statements, library marks, effective definition, `PAR-I-OVERRIDDEN`; `scale`/`scalm`/`search` behaviour unchanged (REQ-PAR-060…062). | Parser golden tests per dialect, also with 64-byte chunks; Rosetta pair SPICE/Spectre with the same options; existing goldens change only as listed in [changes to existing outputs](comparison/options-and-parameters.md#changes-to-existing-outputs); nightly memory unchanged. |
| 3 | `feat/parse-settings` (done) | `nvn parse --settings` (text, `nvn.parse-settings/1`, `--max-settings`, `--library`), `nvn parse --brief`, counts in the report and the summary, `GET /sides/{a\|b}/settings`, `nvn mcp` tool `parse` (REQ-CLI-031, REQ-CLI-032). | CLI and MCP end-to-end tests. |
| 4 | `feat/compare-settings` (done) | Settings rows, options `compare_settings`, `compare_library_params`, `option_map`, `ignore_options`, `ignore_global_params`, exit code, preset value, waiver targets, JSON/CSV/HTML/text summary, `nvn query … settings` (REQ-CMP-100…103, REQ-EXP-002). | Comparison tests SPICE vs SPICE, Spectre vs Spectre and SPICE vs Spectre; schema regenerated; determinism across worker counts. |
| 5 | `feat/ui-options` (done) | *Options* tab, `GET /runs/{run}/settings`, detail panel, *Mark as expected*, user guide (REQ-UI-024). | End-to-end tests in Firefox and the window. |
| 6 | `docs/agents-settings` (done) | Agent skill (`share/nvn/agents/`, `nvn help agents`): the `settings` view, `nvn help fields settings`, `nvn parse --brief` and `--settings`, the MCP `parse` tool and its instructions, the exit code on differing settings. | Skill test green (size, valid commands and topics); `tools/gendocs` output updated. |

## 1.7 — Tracing what drives a net (v1.7.0)

Requested by the product owner on 2026-12-25: from a net, find the gate
that drives it and its inputs, and walk back, for AI agents that debug a
circuit ([`nvn trace`](cli/trace.md)). All three steps are done (#77 to
#80).

The release also contains:

- random netlists that test `nvn compare` on every pull request and every
  night (#65), and the fixes of the 21 defects they found (#67,
  REQ-CMP-035, 036, 047…049, 067, REQ-PAR-039, 041);
- conditional blocks per instance, Spectre `if` / `else` and user functions
  (#68, REQ-PAR-026, REQ-PAR-027);
- drain and source parameters compared per net (#69, #71, REQ-CMP-053);
- matching of renamed circuits and of look-alike blocks (#70, #73, #83,
  REQ-CMP-054, 055, 057), and interchangeable groups (#84, REQ-CMP-058);
- rounding and expressions with undefined names (#75, #76, REQ-CMP-052,
  REQ-CMP-056);
- repeated `xa_cmd` options compared one by one (#86, REQ-PAR-063,
  REQ-CMP-104).

Changes to the results and exit codes of existing comparisons are listed
in the [release note](../docs/release/notes/v1.7.0.md#before-you-upgrade).

| Step | Content | Exit criteria |
| --- | --- | --- |
| 1 | (done) This specification. | Reviewed and merged. |
| 2 | (done) `nvn trace`: supplies, pass gates, function of a stage, walk back, text and JSON (REQ-CLI-033…040). | Tests listed in the specification. |
| 3 | (done) `nvn mcp` tool `trace` and agent skill (REQ-CLI-041), netlist kept between calls (REQ-CLI-042). | MCP end-to-end test, skill test, kept netlist against new reads. |

Later: naming latches and flip-flops, and node values given by the user to
keep only the active path.

## After 1.0 (candidates)

- ~~Manual pairing of devices in the UI ("pair these two").~~ Done:
  `device_map` and *Pair with…* ([manual device pairs](comparison/matching.md#manual-device-pairs)).
- Point-to-point resistance between the pins of a net.
- Net waiver targets, device type rules and workers in the Settings
  dialog, and settings that apply without restarting nvn (left over from
  M7).
- Light theme.
- ~~SPEF input.~~ Done ([SPEF](parsing/dialects/spef.md)). Back-annotation
  of SPEF parasitics onto a schematic netlist of the same cell.
- Netlist anonymiser (`nvn anonymize`) to share bug reports without
  proprietary names.
- ~~Series MOS stack merging.~~ Done: `merge_series_mos`
  ([reduction](comparison/reduction.md)).
- Parallel parasitic fold (union-find over shards) and parallel
  refinement rounds, to meet REQ-GEN-027 at 16 and 64 workers.
- Lower memory per device: drop the parsed netlist's elements once a
  side is elaborated (re-reading the source for the Source view), and
  build result rows on demand.
