# Requirements

> Status: Draft
> Related: [vision](vision.md), [roadmap](../roadmap.md), [testing](../quality/testing.md#requirement-traceability)

This file is the index of all requirements. Each requirement is **defined** in
the linked spec file (the definition there is authoritative); this table gives
a one-line summary, the milestone that delivers it, and its status.

Status values: `Draft` (specified), `Accepted`, `Implemented` (code and tests
merged), `Deprecated`. When a pull request implements a requirement, it
updates the status here.

## Stakeholder requirements

The initial request, and where each point is addressed:

| ID | Request | Addressed in |
| --- | --- | --- |
| SR-01 | Implement the reference design (three screens) using the project's own components. | [UI tokens](../ui/design-tokens.md), [components](../ui/components.md), [screens](../ui/screens/) |
| SR-02 | The application is in English. | REQ-UI-001; [CONTRIBUTING](../../CONTRIBUTING.md#language) |
| SR-03 | Frequent commits, work in branches, pull requests. | [CONTRIBUTING](../../CONTRIBUTING.md), [roadmap](../roadmap.md) |
| SR-04 | A Markdown spec architecture that keeps the project maintainable. | [specs/README](../README.md), [ADR-0001](../adr/0001-spec-first-markdown.md) |
| SR-05 | Runs on Linux without any internet access. | REQ-GEN-001…008, [offline and packaging](../architecture/offline-and-packaging.md) |
| SR-06 | The `nvn` command opens its own window with a bundled engine (no browser needed), with Firefox as fallback. | REQ-CLI-001, REQ-CLI-003, REQ-CLI-004, REQ-CLI-010…023 |
| SR-07 | Inputs can be files or a folder. | REQ-IN-001…005, [sources](../input/sources.md) |
| SR-08 | Netlist formats: Eldo, Spectre, HSPICE, DSPF, SPI (some are redundant); SPEF, and gzipped SPEF and DSPF. | [format detection](../input/format-detection.md), [dialects](../parsing/dialects/) |
| SR-09 | Includes are read. | REQ-INC-001…008, [includes](../input/includes-and-libraries.md) |
| SR-10 | Strong filtering (device names, parameters, etc.). | REQ-FLT-001…011, [filtering](../filtering/overview.md), [query language](../filtering/query-language.md) |
| SR-11 | Multi-core: detect the cores allocated to the LSF job and use them. | REQ-GEN-030…038, [parallelism and resources](../architecture/parallelism-and-resources.md) |
| SR-12 | Usable on 100 GB netlists, but no tests at that size. | REQ-GEN-026…029, REQ-PAR-050…053, REQ-CMP-033, REQ-CMP-061, REQ-CMP-062, REQ-CMP-063, REQ-CMP-064, [performance](../architecture/performance.md), [testing](../quality/testing.md#scaling-tests) |
| SR-13 | Go is the implementation language. | [ADR-0002](../adr/0002-go-single-binary.md) (accepted) |
| SR-14 | Test netlists come from open-source projects (no proprietary examples). | REQ-GEN-040, REQ-GEN-041, [test corpus](../quality/test-corpus.md), `testdata/external/` |
| SR-15 | Compare two SPICE model libraries (`.lib`): sections, models, bins, parameters. | REQ-CMP-080…090, REQ-UI-012, [model libraries](../comparison/model-libraries.md), [ADR-0008](../adr/0008-model-library-comparison.md) |

## System requirements

### General, offline, security, performance

| ID | Summary | Spec | Milestone | Status |
| --- | --- | --- | --- | --- |
| REQ-GEN-001 | No outbound network connection at runtime. | [offline](../architecture/offline-and-packaging.md) | M1 | Implemented |
| REQ-GEN-002 | No DNS, update check, telemetry or licence check. | [offline](../architecture/offline-and-packaging.md) | M1 | Implemented |
| REQ-GEN-003 | All UI assets embedded and served locally. | [offline](../architecture/offline-and-packaging.md) | M1 | Implemented |
| REQ-GEN-004 | Strict Content-Security-Policy. | [offline](../architecture/offline-and-packaging.md) | M1 | Implemented |
| REQ-GEN-005 | No runtime dependency but the kernel (and Firefox for the UI). | [offline](../architecture/offline-and-packaging.md) | M1 | Implemented |
| REQ-GEN-006 | Go modules vendored; offline-buildable source archive. | [offline](../architecture/offline-and-packaging.md) | M1 | Implemented |
| REQ-GEN-007 | CI fails on external URLs in the bundle. | [offline](../architecture/offline-and-packaging.md) | M1 | Implemented |
| REQ-GEN-008 | E2E tests run without external network. | [offline](../architecture/offline-and-packaging.md) | M1 | Implemented |
| REQ-GEN-010 | Bind to 127.0.0.1 by default. | [security](../architecture/security.md) | M1 | Implemented |
| REQ-GEN-011 | 256-bit session token in the launch URL, moved to a cookie. | [security](../architecture/security.md) | M1 | Implemented |
| REQ-GEN-012 | Every request authenticated. | [security](../architecture/security.md) | M1 | Implemented |
| REQ-GEN-013 | Host header check (DNS rebinding). | [security](../architecture/security.md) | M1 | Implemented |
| REQ-GEN-014 | Writes only to config, private temp dir and chosen exports. | [security](../architecture/security.md) | M1 | Implemented |
| REQ-GEN-015 | Limits produce diagnostics, never crashes or unbounded memory. | [security](../architecture/security.md) | M2 | Implemented (parsing limits) |
| REQ-GEN-020 | Parsing ≥ 50 MB/s per worker, also within one large file. | [performance](../architecture/performance.md) | M2 | Draft (extraction outputs meet it since M8: `BenchmarkParseDSPF`, 64 MB of DSPF, 50–55 MB/s on one core of the development host, GC included; text dense in designed devices reads at 15–20 MB/s per worker, bounded by per-device resolution and the per-scope parasitic fold) |
| REQ-GEN-021 | End-to-end time per size class, up to ≤ 30 min for XL. | [performance](../architecture/performance.md) | M4 | Draft (class M measured in M4: 500 k devices against a 200 MB DSPF in 27 s with 4 workers; the nightly job runs a 1 M-device class L benchmark on hosted runners; the reference-host check of classes L and XL is not automated) |
| REQ-GEN-022 | Memory model: parasitic elements not stored. | [performance](../architecture/performance.md) | M4 | Implemented (flat parasitic memory since M3; design growth checked by `TestScalingDesignGrowth` since M8, against the model whose device and net costs were re-measured in M8) |
| REQ-GEN-023 | Filter/sort/page 1 M rows in ≤ 300 ms. | [performance](../architecture/performance.md) | M5 | Implemented (device store: 1 M rows filtered, sorted and paged with five facets in 70–170 ms on 4 workers; sort orders precomputed when a result is classified) |
| REQ-GEN-024 | Bounded DOM size in tables and source view. | [performance](../architecture/performance.md) | M5 | Implemented (tables: one page of at most 250 rows, 100 by default; source view: only the visible lines and 40 more on each side are in the DOM, since M6) |
| REQ-GEN-025 | Progress every 500 ms; cancel within 1 s. | [performance](../architecture/performance.md) | M5 | Draft (job.progress every 250 ms; loading stops within a chunk; since M8 elaboration polls cancellation every 4096 elements per shard and matching between refinement steps; normalisation, reduction and classification still stop only at the end of their stage, so the 1 s bound is not guaranteed for them) |
| REQ-GEN-026 | Class XL (100 GB) supported, never part of a test suite. | [performance](../architecture/performance.md) | M8 | Implemented (supported by design; `TestScalingDesignGrowth` extrapolates XL time and memory, published nightly) |
| REQ-GEN-027 | Parallel efficiency ≥ 70 % up to 16 workers, ≥ 50 % at 64. | [performance](../architecture/performance.md) | M8 | Draft (not met: about 30 % end to end with 4 workers in M8; the per-scope parasitic fold, netlist assembly, matching refinement and parts of classification are sequential; measured and reported by `TestScalingDesignGrowth`, asserted with `NVN_SCALING_MIN_EFFICIENCY`) |
| REQ-GEN-028 | Time linear in input size. | [performance](../architecture/performance.md) | M8 | Implemented (`TestScalingDesignGrowth`: linear fit R² ≥ 0.95 and time per byte stable within ×1.5 as the design grows 8×) |
| REQ-GEN-029 | No test input larger than 2 GB. | [testing](../quality/testing.md#scaling-tests) | M1 | Implemented (`tools/gennetlist` refuses larger outputs; scaling sizes capped at 2 GB) |
| REQ-GEN-030 | Worker count = min(affinity, cgroup quota, scheduler slots) or override. | [parallelism](../architecture/parallelism-and-resources.md) | M1 | Implemented |
| REQ-GEN-031 | LSF slots on this host from `LSB_MCPU_HOSTS` and fallbacks. | [parallelism](../architecture/parallelism-and-resources.md) | M1 | Implemented |
| REQ-GEN-032 | Multi-host LSF allocation: local slots only, with a note. | [parallelism](../architecture/parallelism-and-resources.md) | M1 | Implemented |
| REQ-GEN-033 | Oversubscription warning for `-j` above the allocation. | [parallelism](../architecture/parallelism-and-resources.md) | M1 | Implemented |
| REQ-GEN-034 | Memory limit detection (cgroups, rlimits) and GC limit. | [parallelism](../architecture/parallelism-and-resources.md) | M1 | Implemented |
| REQ-GEN-035 | Memory pre-check before parsing. | [parallelism](../architecture/parallelism-and-resources.md) | M3 | Implemented (estimate from head samples since M3, DSPF devices from `*\|I` records and measured costs since M8; ±25 % checked by the scaling job from 100 MB) |
| REQ-GEN-036 | Resources and their source reported (terminal, UI, exports). | [parallelism](../architecture/parallelism-and-resources.md) | M1 | Implemented (terminal, UI, `nvn parse`; exports when they exist) |
| REQ-GEN-037 | Every size-dependent stage runs in parallel. | [parallelism](../architecture/parallelism-and-resources.md) | M4 | Draft (parsing, elaboration, normalisation, the MOS merge, device classification, capacitance rows and, since M8, the matching graph run in parallel; matching refinement and the parasitic fold of one scope run on one worker) |
| REQ-GEN-038 | Parallelism never changes results. | [parallelism](../architecture/parallelism-and-resources.md) | M2 | Implemented (parsing; comparison since M4) |
| REQ-GEN-039 | No parallel overhead with 1 worker. | [performance](../architecture/performance.md) | M2 | Implemented |
| REQ-GEN-040 | Every external test file has a manifest entry and its licence. | [test corpus](../quality/test-corpus.md) | M0 | Implemented |
| REQ-GEN-041 | Only permissive files committed; copyleft files fetched on demand. | [test corpus](../quality/test-corpus.md) | M0 | Implemented |

### Command line

| ID | Summary | Spec | Milestone | Status |
| --- | --- | --- | --- | --- |
| REQ-CLI-001 | `nvn` starts the server and opens Firefox. | [CLI](../cli/nvn-command.md) | M1 | Implemented |
| REQ-CLI-002 | Inputs start loading immediately. | [CLI](../cli/nvn-command.md) | M5 | Implemented |
| REQ-CLI-003 | Browser selection order (`--browser`, `NVN_BROWSER`, firefox, firefox-esr, xdg-open); with the window, the order of REQ-CLI-010 with `window = "never"`. | [CLI](../cli/nvn-command.md) | M1 | Implemented |
| REQ-CLI-004 | No display → print URL and SSH forwarding hint. | [CLI](../cli/nvn-command.md) | M1 | Implemented |
| REQ-CLI-005 | Server exit conditions (signals, Quit, idle timeout). | [CLI](../cli/nvn-command.md) | M1 | Implemented |
| REQ-CLI-006 | Byte-identical batch JSON for identical inputs. | [CLI](../cli/nvn-command.md) | M4 | Implemented (`nvn compare --json`) |
| REQ-CLI-007 | Exit codes. | [CLI](../cli/nvn-command.md) | M1 | Implemented |
| REQ-CLI-010 | Open the UI: `--browser`, `NVN_BROWSER`, embedded window, then Firefox, firefox-esr, xdg-open. | [embedded window](../cli/embedded-window.md) | 1.4 | Implemented |
| REQ-CLI-011 | Window mode `auto`/`always`/`never`: `--window`, `--no-window`, `NVN_WINDOW`, config `window`. | [embedded window](../cli/embedded-window.md) | 1.4 | Implemented |
| REQ-CLI-012 | Window unavailable: reason printed, Firefox fallback in `auto`, none in `always`; start-up timeout (15 s, configurable). | [embedded window](../cli/embedded-window.md) | 1.4 | Implemented |
| REQ-CLI-013 | Window runs on a host with only glibc ≥ 2.28 and a display; every linked or `dlopen`ed library bundled, `RUNPATH` set with `patchelf`. | [embedded window](../cli/embedded-window.md) | 1.4 | Implemented |
| REQ-CLI-014 | Runtime build: pinned CEF (SHA-256), cgo helper (`cef` tag) and C sub-process from Rocky Linux 8 on native runners, ELF checks, CEF freshness check; `nvn` stays static. | [embedded window](../cli/embedded-window.md) | 1.4 | Implemented |
| REQ-CLI-015 | Launch URL and token given to the helper on stdin only. | [embedded window](../cli/embedded-window.md) | 1.4 | Implemented |
| REQ-CLI-016 | Window loads only the session origin; same-origin new tabs open new windows. | [embedded window](../cli/embedded-window.md) | 1.4 | Implemented |
| REQ-CLI-017 | In-memory profile, `--no-proxy-server`, every Chromium network feature off. | [embedded window](../cli/embedded-window.md) | 1.4 | Implemented |
| REQ-CLI-018 | Software rendering by default (`NVN_WINDOW_GPU=1` to change); audio muted. | [embedded window](../cli/embedded-window.md) | 1.4 | Implemented |
| REQ-CLI-019 | Namespace sandbox when allowed (single-threaded C sub-process), else no sandbox with a note; never setuid. | [embedded window](../cli/embedded-window.md) | 1.4 | Implemented |
| REQ-CLI-020 | Closing the last window asks the page, then stops nvn unless another tab is connected. | [embedded window](../cli/embedded-window.md) | 1.4 | Implemented |
| REQ-CLI-021 | Stopping nvn closes the helper and CEF processes (stdin, `SIGTERM` after 1 s, `SIGKILL` after 3 s). | [embedded window](../cli/embedded-window.md) | 1.4 | Implemented |
| REQ-CLI-022 | Remote debugging and test switches only in `window_test` builds; `command_line_args_disabled`; release check. | [embedded window](../cli/embedded-window.md) | 1.4 | Implemented |
| REQ-CLI-023 | Helper started with a private environment (`HOME`, `XDG_*`, `TMPDIR` in the private temp dir; display and `XAUTHORITY` kept). | [embedded window](../cli/embedded-window.md#protocol-between-nvn-and-the-helper) | 1.4 | Implemented |
| REQ-CLI-024 | `--json-detail summary\|differences\|all` bounds the JSON of `nvn compare` and `nvn parse`; `detail` and `omitted` say what was left out. | [CLI](../cli/nvn-command.md#batch-mode-nvn-compare), [exports](../reports/exports.md#json-detail) | 1.5 | Implemented |
| REQ-CLI-025 | `nvn query RESULT [VIEW [QUERY]]`: paged rows of a saved result with the query language, one row in full with `--id`, text or JSON. | [CLI](../cli/nvn-command.md#query-mode-nvn-query) | 1.5 | Implemented |
| REQ-CLI-026 | Coded usage errors with suggestions, `--error-format json`, `nvn help fields`, `nvn help codes`, `nvn schema`, JSON `version` and `presets list`, help examples. | [CLI](../cli/nvn-command.md#errors-and-help-for-scripts-and-ai-agents) | 1.5 | Implemented |
| REQ-CLI-027 | No interface in CI or an agent (`CLI-E-NONINTERACTIVE`), `--progress json`, report header on standard error when piped, hints for frequent codes. | [CLI](../cli/nvn-command.md#errors-and-help-for-scripts-and-ai-agents) | 1.5 | Implemented |
| REQ-CLI-028 | `nvn estimate A [B]`: devices, nets, advised cores, expected peak and requested memory, expected time (calibrated on measurements) and an LSF line from file sizes and heads, without parsing; text or JSON. | [CLI](../cli/nvn-command.md#estimate-mode-nvn-estimate) | 1.5 | Implemented |
| REQ-CLI-029 | Skill for AI agents (short `SKILL.md` and reference pages) embedded, printed by `nvn help agents [TOPIC]`, shipped in `share/nvn/agents/`, one line in `nvn --help`. | [CLI](../cli/nvn-command.md#skill-for-ai-agents) | 1.5 | Implemented |
| REQ-CLI-030 | `nvn mcp`: MCP server on stdio (versions 2026-07-28 and 2024-11-05 to 2025-11-25) with the tools compare, query, estimate and help, answering as the command line. | [CLI](../cli/nvn-command.md#mcp-server-nvn-mcp) | 1.5 | Implemented |
| REQ-CLI-031 | `nvn parse --settings`: options and global parameters of one side, effective and overridden, text and JSON, bounded by `--max-settings`; library parameters on request. | [options and parameters](../comparison/options-and-parameters.md#listing-one-netlist-nvn-parse---settings) | 1.6 | Implemented |
| REQ-CLI-032 | `nvn mcp` tool `parse`: one netlist's brief report or settings, short text by default. | [CLI](../cli/nvn-command.md#mcp-server-nvn-mcp) | 1.6 | Implemented |
| REQ-CLI-033 | `nvn trace PATH --node NET`: drivers of nets of one netlist, read like `nvn parse`, without a comparison. | [trace](../cli/trace.md#command) | 1.7 | Implemented |
| REQ-CLI-034 | Supplies from ground aliases, checked name patterns and options, listed in the answer, with warnings. | [trace](../cli/trace.md#supplies) | 1.7 | Implemented |
| REQ-CLI-035 | Pass gate: neither drain nor source reaches a supply, directly or through its stack. | [trace](../cli/trace.md#logic-transistor-or-pass-gate) | 1.7 | Implemented |
| REQ-CLI-036 | Every pass path is given with its gate nets, their closing level and its other net, also beside a logic stage. | [trace](../cli/trace.md#logic-transistor-or-pass-gate) | 1.7 | Implemented |
| REQ-CLI-037 | Function of a logic stage from its pull-up and pull-down conditions: gate, released, ratioed or one-sided. | [trace](../cli/trace.md#function-of-a-logic-stage) | 1.7 | Implemented |
| REQ-CLI-038 | Custom complex gates give their equation, whatever the shape of their stacks. | [trace](../cli/trace.md#function-of-a-logic-stage) | 1.7 | Implemented |
| REQ-CLI-039 | Every driver is listed when it is not clear; ports, devices, black boxes and loops are named. | [trace](../cli/trace.md#other-drivers) | 1.7 | Implemented |
| REQ-CLI-040 | Bounded text and `nvn.trace/1` JSON, deterministic. | [trace](../cli/trace.md#output) | 1.7 | Implemented |
| REQ-CLI-041 | `nvn mcp` tool `trace`. | [trace](../cli/trace.md#mcp-and-agent-skill) | 1.7 | Implemented |
| REQ-CLI-042 | `nvn mcp` keeps the last netlist traced in memory, with the answers of a new read. | [trace](../cli/trace.md#mcp-and-agent-skill) | 1.7 | Implemented |

### Inputs and includes

| ID | Summary | Spec | Milestone | Status |
| --- | --- | --- | --- | --- |
| REQ-IN-001 | Files and folders accepted by every input way. | [sources](../input/sources.md) | M3 | Implemented (command line, path field, file browser, drag and drop of files and folders, paste) |
| REQ-IN-002 | Server-side path field and file browser. | [sources](../input/sources.md) | M5 | Implemented |
| REQ-IN-003 | Transparent `.gz` decompression. | [sources](../input/sources.md) | M2 | Implemented |
| REQ-IN-004 | Folder entry-file discovery algorithm. | [sources](../input/sources.md) | M3 | Implemented (deselection of entry files in the side card since M5) |
| REQ-IN-005 | Duplicate subcircuit policy. | [sources](../input/sources.md) | M2 | Implemented |
| REQ-IN-010 | Dialect detected per file. | [format detection](../input/format-detection.md) | M3 | Implemented |
| REQ-IN-011 | Forced dialect scope. | [format detection](../input/format-detection.md) | M3 | Implemented |
| REQ-IN-012 | Dialect confidence recorded and shown. | [format detection](../input/format-detection.md) | M3 | Implemented (IR, `nvn parse` and the side card) |
| REQ-IN-013 | Parameters text (both sides, one side) read before the netlist. | [sources](../input/sources.md#parameters) | 1.1 | Implemented |
| REQ-INC-001 | All include/library statements, also inside subcircuits. | [includes](../input/includes-and-libraries.md) | M2 | Implemented |
| REQ-INC-002 | Exact library section selection. | [includes](../input/includes-and-libraries.md) | M2 | Implemented |
| REQ-INC-003 | Environment variable and `~` expansion. | [includes](../input/includes-and-libraries.md) | M2 | Implemented |
| REQ-INC-004 | Relative include resolution order. | [includes](../input/includes-and-libraries.md) | M2 | Implemented |
| REQ-INC-005 | Ambiguous resolution reported. | [includes](../input/includes-and-libraries.md) | M2 | Implemented |
| REQ-INC-006 | Missing include does not stop loading. | [includes](../input/includes-and-libraries.md) | M2 | Implemented |
| REQ-INC-007 | Model library read modes. | [includes](../input/includes-and-libraries.md) | M2 | Implemented |
| REQ-INC-008 | Include tree with fix actions in the UI. | [includes](../input/includes-and-libraries.md) | M5 | Implemented (*Locate file…* adds the folder that makes the written path resolve as a search path) |

### Parsing and dialects

| ID | Summary | Spec | Milestone | Status |
| --- | --- | --- | --- | --- |
| REQ-PAR-001 | Source location on every IR object. | [IR](../parsing/intermediate-representation.md) | M2 | Implemented |
| REQ-PAR-002 | Stable JSON serialisation of the IR. | [IR](../parsing/intermediate-representation.md) | M2 | Implemented |
| REQ-PAR-010 | Title-line rule. | [lexical rules](../parsing/lexical-rules.md) | M2 | Implemented |
| REQ-PAR-011 | Language of Spectre-included files. | [lexical rules](../parsing/lexical-rules.md) | M3 | Implemented |
| REQ-PAR-020 | `M` = mega in Spectre, milli in SPICE. | [values](../parsing/values-units-expressions.md) | M3 | Implemented |
| REQ-PAR-021 | Geometry `scale` option applied. | [values](../parsing/values-units-expressions.md) | M2 | Implemented (option read in M2; applied at elaboration since M4) |
| REQ-PAR-022 | Parameter resolution order. | [values](../parsing/values-units-expressions.md) | M2 | Implemented (scopes in M2; per-instance evaluation since M4) |
| REQ-PAR-023 | Unevaluable expressions do not stop loading. | [values](../parsing/values-units-expressions.md) | M2 | Implemented |
| REQ-PAR-024 | Per-side `scale` option and suspicious-geometry warning. | [values](../parsing/values-units-expressions.md) | M2 | Implemented |
| REQ-PAR-025 | Known names of an expression that cannot be evaluated are replaced by their values. | [values](../parsing/values-units-expressions.md#expressions) | 1.6 | Implemented |
| REQ-PAR-026 | User functions from `.func`, `.param f(x)` and Spectre `real`. | [values](../parsing/values-units-expressions.md#expressions) | after 1.6 | Implemented |
| REQ-PAR-027 | Conditional blocks (`.if`, Spectre `if`), chosen per instance when they depend on the parameters of the cell. | [lexical rules](../parsing/lexical-rules.md#conditional-blocks) | after 1.6 | Implemented |
| REQ-PAR-030 | Nodes / master split for M, D, Q, J, X. | [device classification](../parsing/device-classification.md) | M2 | Implemented |
| REQ-PAR-031 | Value vs model disambiguation for R, C, L. | [device classification](../parsing/device-classification.md) | M2 | Implemented |
| REQ-PAR-032 | Device kind from naming rules when models are missing. | [device classification](../parsing/device-classification.md) | M2 | Implemented (ambiguous names, with a logic-gate word, decided by the share of transistors since 1.1) |
| REQ-PAR-033 | Black-box rules. | [device classification](../parsing/device-classification.md) | M2 | Implemented (parse-level kinds in M2; elaboration since M4) |
| REQ-PAR-034 | 3-terminal MOS handling. | [device classification](../parsing/device-classification.md) | M2 | Implemented (3 to 6 nodes accepted; implicit bulk on a placeholder net at elaboration since M4) |
| REQ-PAR-035 | Parasitic element rules. | [device classification](../parsing/device-classification.md) | M3 | Implemented (counts per rule in the side summary since M5) |
| REQ-PAR-036 | PDK device wrappers become one device, never flattened. | [device classification](../parsing/device-classification.md) | M2 | Implemented |
| REQ-PAR-037 | `pin_swap`: permutable pins of black-box cells (e.g. drain/source of an unrecognised MOS wrapper). | [device classification](../parsing/device-classification.md) | 1.1 | Implemented |
| REQ-PAR-038 | User lists of MOS names (`nmos_cells`, `pmos_cells`) and exclusions (`not_mos_cells`); wider built-in detection. | [device classification](../parsing/device-classification.md) | 1.1 | Implemented |
| REQ-PAR-039 | The model of a switch, a line or a MESFET is its master, not a node. | [device classification](../parsing/device-classification.md) | after 1.6 | Implemented |
| REQ-PAR-040 | Diagnostics storage bounded. | [diagnostics](../parsing/diagnostics.md) | M2 | Implemented |
| REQ-PAR-041 | Numbers after the model of a D, Q or J: area, then the perimeter of a diode. | [device classification](../parsing/device-classification.md) | after 1.6 | Implemented |
| REQ-PAR-050 | Positional reads in fixed 16 MiB chunks; files never loaded whole. | [chunked parsing](../parsing/chunked-parsing.md) | M2 | Implemented |
| REQ-PAR-051 | Ordered merge of chunk results. | [chunked parsing](../parsing/chunked-parsing.md) | M2 | Implemented |
| REQ-PAR-052 | Same IR for any chunk size. | [chunked parsing](../parsing/chunked-parsing.md) | M2 | Implemented |
| REQ-PAR-053 | Sparse line checkpoints every 64 KiB. | [chunked parsing](../parsing/chunked-parsing.md) | M2 | Implemented |
| REQ-PAR-060 | Every option definition kept (flags, Spectre options, statement name, location), in reading order. | [options and parameters](../comparison/options-and-parameters.md#option-statements-per-dialect) | 1.6 | Implemented |
| REQ-PAR-061 | Every top-level parameter definition kept with its location; `-D` is the effective one. | [options and parameters](../comparison/options-and-parameters.md#global-parameters) | 1.6 | Implemented |
| REQ-PAR-062 | Effective definition = last in reading order; names without case in every dialect; `PAR-I-OVERRIDDEN`. | [options and parameters](../comparison/options-and-parameters.md#effective-definition) | 1.6 | Implemented |
| REQ-PAR-063 | Every definition of a cumulative option (`xa_cmd`) is effective, in reading order. | [options and parameters](../comparison/options-and-parameters.md#cumulative-options) | 1.7 | Implemented |
| REQ-DIA-001 | DSPF node membership from `*\|P`, `*\|I`, `*\|S`. | [DSPF](../parsing/dialects/dspf.md) | M3 | Implemented |
| REQ-DIA-002 | DSPF divider kept, mapped for anchoring. | [DSPF](../parsing/dialects/dspf.md) | M3 | Implemented (names and divider kept; mapped to `.` by name normalisation since M4) |
| REQ-DIA-010 | SPEF header read from the head; units applied, typical value of triplets. | [SPEF](../parsing/dialects/spef.md#header) | 1.3 | Implemented |
| REQ-DIA-011 | SPEF name map references resolved everywhere. | [SPEF](../parsing/dialects/spef.md#name-map) | 1.3 | Implemented |
| REQ-DIA-012 | SPEF file read as the `*DESIGN` cell with `*PORTS` as ports. | [SPEF](../parsing/dialects/spef.md#design-cell-and-ports) | 1.3 | Implemented |
| REQ-DIA-013 | SPEF `*D_NET` sections read like DSPF net sections, parasitics reduced. | [SPEF](../parsing/dialects/spef.md#net-sections) | 1.3 | Implemented |
| REQ-DIA-014 | SPEF coupling capacitors listed in both nets counted once. | [SPEF](../parsing/dialects/spef.md#net-sections) | 1.3 | Implemented |
| REQ-DIA-015 | SPEF instances built as black boxes from `*I` records. | [SPEF](../parsing/dialects/spef.md#instances) | 1.3 | Implemented |
| REQ-DIA-016 | SPEF parsed in parallel chunks, result independent of chunking. | [SPEF](../parsing/dialects/spef.md#parallel-parsing) | 1.3 | Implemented |

### Comparison

| ID | Summary | Spec | Milestone | Status |
| --- | --- | --- | --- | --- |
| REQ-CMP-001 | Deterministic results. | [pipeline](../comparison/pipeline.md) | M4 | Implemented |
| REQ-CMP-002 | Reclassification without re-matching. | [pipeline](../comparison/pipeline.md) | M5 | Implemented |
| REQ-CMP-010 | Symmetric, non-merging name normalisation. | [normalisation](../comparison/normalization.md) | M4 | Implemented |
| REQ-CMP-011 | Parameter aliases per device kind. | [normalisation](../comparison/normalization.md) | M4 | Implemented |
| REQ-CMP-020 | Top-cell selection order. | [hierarchy](../comparison/hierarchy.md) | M4 | Implemented |
| REQ-CMP-021 | Per-subcircuit mode preconditions. | [hierarchy](../comparison/hierarchy.md) | M6 | Implemented |
| REQ-CMP-022 | No top cell: every subcircuit compared with the one of the same name. | [hierarchy](../comparison/hierarchy.md#all-cells-no-top-cell) | 1.1 | Implemented |
| REQ-CMP-030 | Parasitic folding: section, naming, then network strategy. | [reduction](../comparison/reduction.md) | M3 | Implemented |
| REQ-CMP-031 | Folding never merges two named nets. | [reduction](../comparison/reduction.md) | M3 | Implemented |
| REQ-CMP-032 | Parallel MOS merge rules. | [reduction](../comparison/reduction.md) | M4 | Implemented |
| REQ-CMP-033 | Parasitic elements reduced while parsing, never stored. | [reduction](../comparison/reduction.md) | M3 | Implemented |
| REQ-CMP-034 | Series MOS stack merge rules (`merge_series_mos`). | [reduction](../comparison/reduction.md#8-merge-series-mos-stacks) | 1.3 | Implemented |
| REQ-CMP-035 | `min_cap` applies to the sum of a net pair, never to single capacitors. | [capacitance](../comparison/capacitance.md#small-net-pairs) | after 1.6 | Implemented |
| REQ-CMP-036 | Cell by cell, an instance on one net is dropped only when its cell shows nothing more. | [reduction](../comparison/reduction.md#3-shorted-devices) | after 1.6 | Implemented |
| REQ-CMP-040 | Anchored colour refinement procedure. | [matching](../comparison/matching.md) | M4 | Implemented |
| REQ-CMP-041 | Rename/shuffle invariance. | [matching](../comparison/matching.md) | M4 | Implemented |
| REQ-CMP-042 | Local effect of one extra device. | [matching](../comparison/matching.md) | M4 | Implemented |
| REQ-CMP-043 | Matching complexity bound. | [matching](../comparison/matching.md) | M4 | Implemented (partition refinement processing the smaller halves) |
| REQ-CMP-044 | `device_map` entries are anchors with method `manual`. | [matching](../comparison/matching.md#manual-device-pairs) | 1.3 | Implemented |
| REQ-CMP-045 | Inapplicable `device_map` entries skipped with `CMP-W-DEVICE-MAP`. | [matching](../comparison/matching.md#manual-device-pairs) | 1.3 | Implemented |
| REQ-CMP-046 | Manual pairs that repeat automatic pairs change nothing else. | [matching](../comparison/matching.md#manual-device-pairs) | 1.3 | Implemented |
| REQ-CMP-047 | Mutual inductances compared by the inductors they couple. | [matching](../comparison/matching.md#mutual-inductances) | after 1.6 | Implemented |
| REQ-CMP-048 | Ground never paired with an internal net by itself. | [matching](../comparison/matching.md#anchors) | after 1.6 | Implemented |
| REQ-CMP-049 | Substrate nets (`$SUB=`) compared, unless a side gives none for a model. | [matching](../comparison/matching.md#substrates) | after 1.6 | Implemented |
| REQ-CMP-050 | Numeric equality with relative and absolute tolerance. | [parameter diff](../comparison/parameter-diff.md) | M4 | Implemented |
| REQ-CMP-052 | Relative difference of expressions that cannot be evaluated, when independent of the undefined names. | [parameter diff](../comparison/parameter-diff.md#expressions-that-cannot-be-evaluated) | 1.1 | Implemented |
| REQ-CMP-053 | Drain and source parameters compared per net when `d` and `s` are exchanged. | [parameter diff](../comparison/parameter-diff.md#drain-and-source-parameters) | after 1.6 | Implemented |
| REQ-CMP-054 | Changes in regular structures stay local when all names differ. | [matching](../comparison/matching.md#extension-around-a-difference) | after 1.6 | Implemented |
| REQ-CMP-055 | Blocks that only sizes or loops tell apart are not paired crosswise. | [matching](../comparison/matching.md#telling-ties-apart) | after 1.6 | Implemented |
| REQ-CMP-056 | Values that only differ by the rounding of a computation are equal, at tolerance 0 too. | [parameter diff](../comparison/parameter-diff.md#numeric-comparison) | after 1.6 | Implemented |
| REQ-CMP-057 | Nets paired by all their paired neighbours together; nets of very different sizes wait. | [matching](../comparison/matching.md#extension-around-a-difference) | after 1.6 | Implemented |
| REQ-CMP-058 | Devices and nets that nothing tells apart reported by interchangeable groups. | [matching](../comparison/matching.md#interchangeable-groups) | after 1.6 | Implemented |
| REQ-CMP-060 | Capacitance per unordered net pair. | [capacitance](../comparison/capacitance.md) | M4 | Implemented |
| REQ-CMP-061 | Top contributors kept; full list by re-scan. | [capacitance](../comparison/capacitance.md) | M6 | Implemented (the re-scan reads the side twice; on a DSPF side, only the header and the two nets' sections since M8) |
| REQ-CMP-062 | Exact 128-bit fixed-point capacitance sums. | [capacitance](../comparison/capacitance.md) | M3 | Implemented |
| REQ-CMP-063 | Total parasitic resistance per net, streamed while folding. | [resistance](../comparison/resistance.md#aggregation-per-side) | after 1.2 | Implemented |
| REQ-CMP-064 | Exact 128-bit fixed-point resistance sums. | [resistance](../comparison/resistance.md#aggregation-per-side) | after 1.2 | Implemented |
| REQ-CMP-065 | Resistance compared only when both sides have parasitic resistance; tolerance per paired net. | [resistance](../comparison/resistance.md#comparison) | after 1.2 | Implemented |
| REQ-CMP-066 | Capacitors with values that cannot be evaluated merged, paired and compared per common factor (`3*number` → `5*number` is 3 → 5). | [capacitance](../comparison/capacitance.md#values-that-cannot-be-evaluated) | 1.6 | Implemented |
| REQ-CMP-067 | Capacitance to a net of one side only is a difference; nets that only capacitors reach are paired by their capacitance. | [capacitance](../comparison/capacitance.md#cross-side-pairing) | after 1.6 | Implemented |
| REQ-CMP-070 | Waivers apply only while valid; stale waivers reported. | [waivers](../comparison/waivers.md) | M7 | Implemented |
| REQ-CMP-071 | Default waiver file under `~/.local/nvn/waivers/`. | [waivers](../comparison/waivers.md) | M7 | Implemented |
| REQ-CMP-080 | `compare_mode`: libraries chosen automatically when both sides are libraries. | [model libraries](../comparison/model-libraries.md#choosing-the-mode) | 1.2 | Implemented (`compare_mode`, `--libraries`/`--netlists`, `LIB-I-MODE` in `nvn compare`; a model file's `.subckt` counts as a macro-model wrapper only when it has parameters or a model card of its own, see [implementation notes](../comparison/model-libraries.md#implementation-notes-12-step-3); Load screen switch in step 5) |
| REQ-CMP-081 | Each library section read like `.lib file section`; files parsed once per side. | [model libraries](../comparison/model-libraries.md#reading-a-library-side) | 1.2 | Implemented (reading, `nvn parse --sections`, the `sections` option and `--section`) |
| REQ-CMP-082 | Sections paired by name and `section_map`. | [model libraries](../comparison/model-libraries.md#pairing-sections) | 1.2 | Implemented |
| REQ-CMP-083 | Model and section parameters evaluated in their section; compared by value. | [model libraries](../comparison/model-libraries.md#evaluating-values) | 1.2 | Implemented |
| REQ-CMP-084 | Models paired by name; structural fields, then parameters with tolerances. | [model libraries](../comparison/model-libraries.md#pairing-and-diffing-models) | 1.2 | Implemented |
| REQ-CMP-085 | Bins paired by range, not number; coverage compared per family. | [model libraries](../comparison/model-libraries.md#bins) | 1.2 | Implemented |
| REQ-CMP-086 | Section parameters compared. | [model libraries](../comparison/model-libraries.md#section-parameters) | 1.2 | Implemented |
| REQ-CMP-087 | Macro-model subcircuits compared cell by cell per section. | [model libraries](../comparison/model-libraries.md#macro-model-subcircuits) | 1.2 | Implemented (`subckt` rows and their devices with `section` in `nvn compare --libraries`; each cell is compared in every section, see [implementation notes](../comparison/model-libraries.md#implementation-notes-12-step-4)) |
| REQ-CMP-088 | Encrypted blocks and Verilog-A files compared by SHA-256. | [model libraries](../comparison/model-libraries.md#encrypted-blocks-and-verilog-a) | 1.2 | Implemented (`encrypted` and `ahdl` rows; Spectre `pragma protect` blocks included) |
| REQ-CMP-089 | Deterministic, parallel library comparison; shared section-independent values. | [model libraries](../comparison/model-libraries.md#determinism-parallelism-and-memory) | 1.2 | Implemented (card values that depend on no parameter are evaluated once per side; the memory pre-check does not count library values yet) |
| REQ-CMP-090 | Netlist mode: `model_changed` flag when the cards of a paired device differ. | [model libraries](../comparison/model-libraries.md#model-cards-in-netlist-comparisons) | 1.2 | Implemented (global cards only, local cards get a reason; merged devices whose cards differ are not compared, see [implementation notes](../comparison/model-libraries.md#implementation-notes-12-step-6)) |
| REQ-CMP-100 | Settings paired by kind and name (without case, `option_map`); library parameters only on request; netlist mode, not with SPEF. | [options and parameters](../comparison/options-and-parameters.md#pairing) | 1.6 | Implemented |
| REQ-CMP-101 | Setting values compared: numbers with tolerance, parameter expressions by value, flags by presence, text otherwise. | [options and parameters](../comparison/options-and-parameters.md#comparing-values) | 1.6 | Implemented |
| REQ-CMP-102 | Differing settings fail `--fail-on any` (default); never change topology or device `differences`. | [options and parameters](../comparison/options-and-parameters.md#statuses) | 1.6 | Implemented |
| REQ-CMP-103 | Settings rows deterministic whatever the number of workers. | [options and parameters](../comparison/options-and-parameters.md#determinism-and-parallelism) | 1.6 | Implemented |
| REQ-CMP-104 | Definitions of a cumulative option compared one by one, in order. | [options and parameters](../comparison/options-and-parameters.md#pairing) | 1.7 | Implemented |

### Filtering

| ID | Summary | Spec | Milestone | Status |
| --- | --- | --- | --- | --- |
| REQ-FLT-001 | Scope exclusions counted and listed. | [filtering](../filtering/overview.md) | M5 | Implemented (devices; in per-subcircuit mode rules apply within each cell pair and their counts are summed) |
| REQ-FLT-002 | Facets and query box in two-way sync. | [filtering](../filtering/overview.md) | M5 | Implemented |
| REQ-FLT-003 | Facet counts exclude their own clause. | [filtering](../filtering/overview.md) | M5 | Implemented |
| REQ-FLT-004 | View state in the URL fragment. | [filtering](../filtering/overview.md) | M6 | Implemented |
| REQ-FLT-010 | Text matching follows the name-case rule. | [query language](../filtering/query-language.md) | M5 | Implemented |
| REQ-FLT-011 | Query errors with ranges and suggestions. | [query language](../filtering/query-language.md) | M5 | Implemented |

### UI, API, configuration, exports

| ID | Summary | Spec | Milestone | Status |
| --- | --- | --- | --- | --- |
| REQ-UI-001 | All UI text in English, in one strings module. | [interaction](../ui/interaction-and-accessibility.md) | M1 | Implemented |
| REQ-UI-002 | Semantic, labelled controls. | [interaction](../ui/interaction-and-accessibility.md) | M5 | Implemented |
| REQ-UI-003 | Colour never the only signal. | [interaction](../ui/interaction-and-accessibility.md) | M5 | Implemented |
| REQ-UI-004 | UI never blocks on jobs. | [interaction](../ui/interaction-and-accessibility.md) | M5 | Implemented |
| REQ-UI-010 | Source view fetches line ranges only. | [source view](../ui/screens/source.md) | M6 | Implemented |
| REQ-UI-011 | Side panels, drawers and the source split resizable with the mouse. | [interaction](../ui/interaction-and-accessibility.md#resizable-panels) | 1.1 | Implemented |
| REQ-UI-012 | Library mode: Models and Sections tabs in the results shell. | [Models screen](../ui/screens/models.md) | 1.2 | Implemented |
| REQ-UI-020 | *Pair with…* adds a manual device pair and re-runs. | [Devices view](../ui/screens/devices.md#pairing-devices-by-hand) | 1.3 | Implemented |
| REQ-UI-021 | UI works in the runtime's Chromium and Firefox ESR 115+. | [embedded window](../cli/embedded-window.md) | 1.4 | Implemented |
| REQ-UI-022 | `beforeunload` confirmation while a job runs. | [embedded window](../cli/embedded-window.md) | 1.4 | Implemented |
| REQ-UI-023 | In the window: server-side file browser and writes, no upload, download or external drop. | [embedded window](../cli/embedded-window.md#files-no-upload-or-download-in-the-window) | 1.4 | Implemented |
| REQ-UI-024 | *Options* tab: settings rows of the run, with source links. | [Options screen](../ui/screens/options.md) | 1.6 | Implemented |
| REQ-UI-025 | A control for every comparison option on the Load screen. | [Load screen](../ui/screens/load-and-configure.md#advanced-section) | 1.6 | Implemented |
| REQ-UI-026 | The Capacitance table takes the height of the screen. | [Capacitance tab](../ui/screens/capacitance.md) | 1.6 | Implemented |
| REQ-API-001 | API types generated from Go. | [HTTP API](../api/http-api.md) | M1 | Implemented |
| REQ-API-002 | Preset import and export by server-side path. | [embedded window](../cli/embedded-window.md#files-no-upload-or-download-in-the-window) | 1.4 | Implemented |
| REQ-CFG-001 | Configuration layer order. | [config](../config/presets-and-config.md) | M7 | Implemented |
| REQ-CFG-002 | Unknown keys warn, invalid values fail with location. | [config](../config/presets-and-config.md) | M7 | Implemented |
| REQ-EXP-001 | Self-contained, offline exports. | [exports](../reports/exports.md) | M7 | Implemented |
| REQ-EXP-002 | Settings rows in JSON (`settings`), `settings.csv` and the HTML report. | [exports](../reports/exports.md#settings) | 1.6 | Implemented |
