# The `nvn` command

> Status: Draft
> Related: [architecture](../architecture/overview.md), [security](../architecture/security.md),
> [input sources](../input/sources.md), [presets and config](../config/presets-and-config.md), [exports](../reports/exports.md),
> [embedded window](embedded-window.md), [trace](trace.md)

## Synopsis

```
nvn [OPTIONS] [A [B]]                 interactive: start the UI in Firefox
nvn compare [OPTIONS] A B             batch: compare and write reports
nvn parse [OPTIONS] PATH...           inspect: parse and print statistics
nvn query [OPTIONS] RESULT [VIEW [Q]] query: rows of a saved result
nvn estimate [OPTIONS] A [B]          size a job: cores, memory, LSF line
nvn trace [OPTIONS] PATH... --node N  what drives a net (see trace.md)
nvn mcp                               MCP server for AI agents (stdio)
nvn presets [list | show NAME]        list or print presets
nvn schema                            JSON Schema of the result document
nvn version
nvn help [COMMAND | resources | fields [VIEW] | codes [PREFIX] | agents [TOPIC]]
```

`A` and `B` are each a **file or a folder** ([input sources](../input/sources.md)).
More than one path per side is given with repeatable `-a`/`-b` options:

```bash
nvn -a top.cir -a extra_models.inc -b pex_out/
```

Positional `A` is equivalent to `-a A`, positional `B` to `-b B`.

## Interactive mode

- **REQ-CLI-001** `nvn` with no sub-command MUST start the local server, print
  the session URL, open it in Firefox, and keep running in the foreground until
  stopped (except in a script or an agent, REQ-CLI-027).
- **REQ-CLI-002** Given input paths, nvn MUST start loading them immediately in
  the background, so that the UI shows parsing progress as soon as it opens.
- With `--run` and both sides given, the comparison starts as soon as both
  sides are loaded and the UI opens on the results screen. Without `--run` the
  UI opens on the *Load & configure* screen.
- With no input, the UI opens on an empty *Load & configure* screen.

Terminal output (colour only on a TTY, disabled by `NO_COLOR`):

```
nvn 1.0.0
  CPU     16 workers (LSF job 812345: 16 slots on cmp042)
  Memory  limit 120 GiB (cgroup memory.max)
  A       sram_ctrl_rev12.cir            eldo     3 files
  B       sram_ctrl_rev13_pex.scs        spectre  12 files
  UI      http://127.0.0.1:43127/?t=3f9c…e1
Opening Firefox… press Ctrl+C to stop.
```

The CPU and memory lines follow [parallelism and resources](../architecture/parallelism-and-resources.md#reporting).

### Browser launch

> nvn first tries its own [embedded window](embedded-window.md) (a
> Chromium engine shipped with nvn) between steps 2 and 3 below, and falls
> back to Firefox when the window is unavailable (REQ-CLI-010…012). The
> order below is the order with `--no-window`.

Firefox is started on the **same host as nvn**, with the `DISPLAY` (or
`WAYLAND_DISPLAY`) of nvn's environment. Inside an LSF job this is the
execution host and the display inherited from the submitting session; no X11
forwarding is involved.

- **REQ-CLI-003** The browser command is chosen in this order:
  1. `--browser CMD`,
  2. environment variable `NVN_BROWSER`,
  3. `firefox` found in `PATH`,
  4. `firefox-esr` found in `PATH`,
  5. `xdg-open` (with a warning that Firefox was not found),
  6. none: print the URL and a hint.
- `CMD` is split into words like a POSIX shell would (quotes respected) but is
  **never** run through a shell. If a word is exactly `%u`, it is replaced by
  the URL; otherwise the URL is appended. Default Firefox arguments:
  `firefox --new-tab <url>`.
- The browser is started detached (new process group, stdin and stdout
  redirected to `/dev/null`, stderr to a file in the private temporary
  directory so that a quick failure can be diagnosed); nvn does not wait for
  it.
- **REQ-CLI-004** If neither `DISPLAY` nor `WAYLAND_DISPLAY` is set, nvn MUST
  NOT try to launch a browser. It prints the URL and an SSH port-forwarding
  example:

  ```
  No display found. From your desktop, run:
    ssh -L 8765:127.0.0.1:43127 <this-host>
  then open http://localhost:8765/?t=3f9c…e1
  ```

- If the browser command exits with an error within 3 seconds, nvn prints the
  URL and, when its error output mentions a locked profile or an instance
  already running (shared NFS home used from another host), suggests
  `--browser "firefox --no-remote -P nvn %u"`.
- `--host` takes an IP address (`localhost` is read as `127.0.0.1`), so that
  binding never needs a name lookup (REQ-GEN-002). A non-loopback address
  without `--allow-remote` is a usage error.

### Lifecycle

- The UI keeps one Server-Sent Events connection open per tab.
- **REQ-CLI-005** The server MUST exit when: the user presses Ctrl+C
  (`SIGINT`) or sends `SIGTERM`; the user chooses *Quit* in the UI; or no tab
  has been connected for `--idle-timeout` (default `15m`, `0` disables).
- On exit, running jobs are cancelled and the private temporary directory is
  removed.
- Several `nvn` processes may run at the same time; each has its own port,
  token and session.

## Batch mode: `nvn compare`

Runs the full pipeline without server or browser and writes reports.

```bash
nvn compare sch.cdl pex.dspf --preset "Schematic vs post-layout" \
    --waivers waivers.toml --report out/report.html --json out/result.json
```

| Option | Meaning |
| --- | --- |
| `--report FILE` | Self-contained HTML report ([exports](../reports/exports.md)). |
| `--json FILE` | Full machine-readable result. |
| `--json-detail summary\|differences\|all` | How much `--json` writes (default `all`): see [JSON detail](../reports/exports.md#json-detail). |
| `--csv DIR` | One CSV per result table (`devices.csv`, `capacitance.csv`, `nets.csv`, `subcircuits.csv`, `settings.csv`; in library mode `sections.csv`, `models.csv`, `model-params.csv`, and `subcircuits.csv`/`devices.csv` when macro-models are compared). |
| `--view QUERY` | Apply a view filter to the exported rows, JSON included ([query language](../filtering/query-language.md)). |
| `--summary` / `--no-summary` | Print a text summary to stdout (default on). |
| `--max-differences N` | List at most N differences in the text summary (default 20; `0` lists them all). In library mode it limits the *Differences (by item)* list. |
| `--max-diagnostics N` | List at most N errors and warnings in the text summary (default 20; `0` lists them all). |
| `--no-diagnostics` | Replace the *Diagnostics* list of the text summary with one line that counts them. The diagnostics still count for `--strict` and are in the JSON result. |
| `--fail-on any\|topology\|never` | Which unwaived differences make the exit code 1 (default `any`). `topology` ignores parameter mismatches, capacitance and resistance differences. With `any`, a simulator option or global parameter that differs also counts (REQ-CMP-102); `topology` ignores it. |
| `--strict` | Treat warnings (unresolved include, unknown statement…) as input errors. |
| `--libraries` / `--netlists` | Force the comparison mode (`compare_mode`); by default it is chosen automatically ([model libraries](../comparison/model-libraries.md#choosing-the-mode)). Also accepted in interactive mode, with `--section` and `--section-map` (since 1.2 step 5). In library mode `--report` writes the [library report](../reports/exports.md#library-mode) and `--view` filters the library rows of the CSV files and the report. |
| `--section NAME` | Library mode: compare only this A section (and its counterpart); repeatable (`sections`). |
| `--section-map A=B` | Library mode: pair A section `A` with B section `B`; repeatable (`section_map`). `(file)` names the implicit section of a side without sections (`--section-map '(file)=ff'`). |

- **REQ-CLI-006** Batch mode MUST produce byte-identical JSON output for
  identical inputs and options (stable ordering, no timestamps unless
  `--timestamps`).
- **REQ-CLI-024** `--json-detail` MUST bound what `--json` writes, so that
  a script or an AI agent can read the result of a large comparison:
  `summary` writes no row, and a document whose size does not grow with
  the inputs (at most `--max-diagnostics` entry files per side and
  diagnostics); `differences` writes only the rows that differ;
  `all` (default) writes every row. A reduced document says so (`detail`)
  and counts what it leaves out (`omitted`). The exit code never depends
  on the detail level ([JSON detail](../reports/exports.md#json-detail)).

## Inspect mode: `nvn parse`

Parses one netlist (one side) and prints: files and detected dialects, the
include tree, subcircuits, counts per device kind, nets, and diagnostics.
`--json FILE` dumps the IR; `--tree` prints only the include tree. Useful for
debugging include paths and dialect detection. `--sections` lists the
library sections of the entry files with their counts of parameters,
models, bins, families, subcircuits, encrypted blocks and Verilog-A
includes, each section read as in a
[library comparison](../comparison/model-libraries.md#reading-a-library-side),
then the files of the side and the diagnostics (each prefixed with its
section), and says whether the side is a library and why
([REQ-CMP-080](../comparison/model-libraries.md#choosing-the-mode)). With
`--json FILE` it writes the same as JSON instead of the IR. `--sections`
and `--tree` cannot be combined. A duplicate section
(`LIB-E-DUPLICATE-SECTION`) makes the exit code 3 only with `--strict`.

`--settings [options|params|all]` prints the simulator options and
global parameters of the side instead of the report, and with `--json
FILE` writes them as a `nvn.parse-settings/1` document
([REQ-CLI-031](../comparison/options-and-parameters.md#listing-one-netlist-nvn-parse---settings)).
`--max-settings N` (default 50, `0` all) bounds each list and
`--library` adds the parameters of model library files. It cannot be
combined with `--tree` or `--sections`. `--brief` prints a short report
whose size does not grow with the inputs
([brief report](../comparison/options-and-parameters.md#brief-report-nvn-parse---brief)).
The default report counts options, global parameters and library
parameters with the hint `Settings: nvn parse --settings`, and the
parse summary (`--json-detail summary`) has `options`, `params` (global
parameters, one per name) and `library_params`.

## Query mode: `nvn query`

Reads rows of a result document written by `nvn compare --json` (any
`--json-detail` but `summary`), without reading the netlists or comparing
again, so that a script or an AI agent can look into a large result a
page at a time.

```bash
nvn compare sch.cdl pex.dspf --json result.json --json-detail differences
nvn query result.json                                  # first differences
nvn query result.json devices 'type:nmos delta>5%' --sort delta:desc
nvn query result.json devices --id 123                 # one row in full
nvn query result.json nets 'net:BL*' --limit 50 --offset 50
nvn query result.json diagnostics INC-E
```

- **REQ-CLI-025** `nvn query RESULT [VIEW [QUERY]]` MUST list the rows of
  a saved result that QUERY selects, a page at a time (20 rows by
  default), and print one row in full with `--id`, with the views and
  the query language of the UI.
- VIEW is `devices` (default; `library` for a library comparison),
  `nets`, `caps`, `subckts`, `settings`, `library` or `diagnostics`. QUERY is a query
  of the view ([query language](../filtering/query-language.md)); as in
  the UI, without a `status` clause the devices and library views list
  only unwaived differences, and the subcircuits view only subcircuits
  with differences. The diagnostics view takes a text instead, matched
  against codes and messages (case ignored).
- What needs the netlists is not available: the `cell` and `file` fields
  of a device give no value when the document lacks them, the aliases of
  side B and the source lines are not known, and capacitance pairs are
  never merged by ground.
- Options: `--sort KEY` (`:desc` for the descending order; the sort keys
  of the view in the [HTTP API](../api/http-api.md)), `--limit N` (1 to
  1,000, default 20), `--offset N`, `--id ID` (a device by its `id`, a
  library row by its `id`, other rows by their index in the document) and
  `--format text|json`.
- Text output: a line `VIEW: N rows match "QUERY"; F to L:` (`1 row
  matches`), a line naming the tab-separated columns, one line per row,
  and `… K more (--offset X)` when rows are left. A capacitance pair
  found on one side only shows `new` or `removed` instead of a delta; a
  diagnostic line starts with its index, for `--id`. JSON output: one
  line, `{"view", "query", "total", "offset", "rows", "omitted"}`, rows
  as in the HTTP API. `--id` prints the row of the document as JSON
  (indented in text format).
- A document written with `--json-detail differences` lacks identical
  rows: when the query may select some (nets, capacitance, a `status`
  clause), the first line counts them: `nets: 0 rows match (5 left out:
  --json-detail differences)`; JSON gives `omitted`, and `--id` on a
  row that is not there says that identical rows were left out. Rows
  without an id of their own (nets, capacitance, subcircuits) are
  indexed in the document read: their index differs between an `all`
  and a `differences` document. A document written
  with `--json-detail summary` has no rows and is refused (exit code 3,
  `IN-E-RESULT`, asking to compare again with `--json-detail
  differences`).
- The diagnostics view keeps the order of the document: `--sort` is a
  usage error there.
- Exit codes: 0, or 2 for an unknown view, an invalid query (with the
  suggestion of the query language), sort key, limit or id, and 3 when
  RESULT cannot be read or is not a result document with rows
  (`IN-E-RESULT`). Usage errors point to `nvn help query`.

## Estimate mode: `nvn estimate`

Sizes a job before it is submitted, for a person or an agent writing a
`bsub` line, in a few lines and without parsing.

- **REQ-CLI-028** `nvn estimate [OPTIONS] A [B]` MUST estimate, from the
  sizes of the input files and the first 64 KiB of each (the
  [memory pre-check](../architecture/performance.md#memory-model)
  model, REQ-GEN-035), the devices, nets and capacitance pairs of each
  side, the advised number of cores, the peak memory and the reading
  time, and print a job line for LSF. It reads no file past its head.
- Folders are scanned as `nvn compare` does (`-r`, `-I`, `-a`/`-b`,
  `--options`, `--set`, the dialect and define options apply); included
  files are not followed, so a netlist made mostly of includes is
  underestimated. Gzip files count five times their size.
- The values are the expected ones, calibrated on measurements, not
  bounds: a job that requests them runs at full speed without being
  killed. Calibration (2026-12-18, `tools/gennetlist` schematic against
  its DSPF extraction, 94 MB, 4-core host): 14.1 s with one worker,
  10.9 s with two, 8.2 s with four; resident memory 2.6 GB without a
  limit, 1.8 GB and the same time with `--memory-limit 2G`. Recalibrate
  from the nightly scaling report.
- Time on one core, t1: expanded input / 6.5 MB/s for a comparison
  (end to end, both sides read), / 14 MB/s for `nvn parse`. Time on n
  cores: t1 × (0.45 + 0.55 / n) (Amdahl's law, serial fraction 0.45
  measured above).
- Advised cores: starting from one, doubled while the run takes more
  than a minute and doubling saves at least 10 % of its time, at most
  64 (with the measured serial fraction, at most 8); `-j N` sets it.
- Expected peak memory: the fixed cost and the read buffers of those
  cores, counted once since the sides are read one after the other,
  plus 1.1 × the memory model of the estimated devices, nets and
  capacitance pairs (the measured peak is about the model, and the
  sampled heads count about 10 % fewer elements);
  `TestScalingDesignGrowth` checks that this part is within 25 % of the
  measured peak heap.
- Requested memory: peak × 1.35 (headroom of the garbage collector,
  which slows down by a third when the limit is within 15 % of the
  live heap) / 0.9 (nvn keeps its heap below 90 % of the memory limit,
  [resources](../architecture/parallelism-and-resources.md)), rounded
  up to 512 MiB; written in G when it is a whole number of gigabytes,
  else in M. `TestScalingDesignGrowth` checks that 90 % of it is at
  least 1.2 × the measured peak heap.
- Shared or slower hosts take longer: the time is what the calibration
  host takes, printed with `~`. The counts of devices and nets are
  rough (`~`): they come from the heads of the files.
- Text output, one line per side then four:

  ```
  A: 1 file, 3.9 MiB, ~138.9k devices, ~208.4k nets
  B: 1 file, 90.0 MiB, ~240.8k devices, ~361.2k nets, ~136.0k cap pairs
  cores: 1
  memory: ~1.6 GiB peak, request 2560M
  time: ~16s with 1 core
  lsf: bsub -n 1 -R "rusage[mem=2560M]" nvn compare sch.cir ext.dspf
  ```

  The LSF line adds `span[hosts=1]` above one core and quotes paths for
  the shell. `--format json` prints one line: `{"sides": [{"side",
  "files", "bytes", "expanded_bytes", "devices", "nets", "cap_pairs"}],
  "cores", "memory_bytes", "request_mem_mb", "seconds", "lsf"}`.
- Exit codes: 0, 2 for a usage error, 3 when a path is missing.

## Skill for AI agents

An agent reads instructions before it uses a tool; they cost it tokens
each time, so they are short and the rest is read on demand.

- **REQ-CLI-029** nvn MUST ship a skill for AI agents: `SKILL.md` (front
  matter `name`, `description`; under 60 lines and 3 KB) with the rules
  (never the interface, compare once then query, estimate large jobs),
  the workflow `compare --json-detail differences` → `query` →
  `help codes`, frequent options and where to read more, and reference
  pages (`reference/results.md`: JSON detail levels, query views,
  statuses, exit codes; `reference/jobs.md`: estimate, cores, memory,
  progress). The files live in `internal/cli/agents/`, are embedded in
  the binary and written by `tools/gendocs` to `share/nvn/agents/` in the
  release archives ([packaging](../architecture/offline-and-packaging.md#deliverables)).
- `nvn help agents` prints `SKILL.md`; `nvn help agents TOPIC` a
  reference page (`results`, `jobs`).
- `nvn --help` has one line for agents, right after the synopsis:
  `AI agents: read 'nvn help agents'`, followed by the path of the
  installed `SKILL.md` when one is found next to the executable or above
  `bin/`.
- A test keeps every command and topic the skill names valid.

## MCP server: `nvn mcp`

Agents that use the Model Context Protocol get nvn as a server with six
tools, without a shell:

```json
{"mcpServers": {"nvn": {"command": "nvn", "args": ["mcp"]}}}
```

- **REQ-CLI-030** `nvn mcp` MUST serve the tools `compare`, `query`,
  `estimate` and `help` over the MCP stdio transport (JSON-RPC 2.0, one
  message per line on standard input and output, logs on standard
  error), with protocol versions 2026-07-28 (`server/discover`, version
  in each request's `_meta`) and 2025-11-25, 2025-06-18, 2025-03-26,
  2024-11-05 (`initialize` handshake, `ping`). It is written with the
  Go standard library.
- Each tool runs the nvn command of the same name in a child `nvn`
  process (the same executable, `NVN_NONINTERACTIVE=1`, text errors) and
  returns what it prints: the answers are those of the command line,
  bounded the same way, and each process has its own memory limit and
  cores. The process of `trace` is kept for a few minutes with the netlist
  it read ([REQ-CLI-042](trace.md#mcp-and-agent-skill)). Tool calls run concurrently and the server keeps answering
  (`ping`, `tools/list`) meanwhile; one `compare`, `parse`, `trace` or
  `estimate` runs at a time, since each uses every core of the job. `notifications/cancelled`
  kills the process of the call, which then gets no answer; so does the
  end of standard input, for every call still running, and the death of
  the server (`Pdeathsig` on Linux). A command killed by a signal (most
  often out of memory) is a tool error that says so and points to the
  estimate tool.
  - `compare` {`a`, `b`, `result`, `detail`, `args`}: writes the result
    (`--json-detail differences` by default, `all` on request) to
    `result` or a new file in a private temporary folder kept after the
    server stops, and returns the text summary (5 differences and 5
    diagnostics unless `args` asks for more), then `result: PATH`;
    `structuredContent` gives `exit_code` and `result`. `args` holds more
    command-line options; `--json` and `--json-detail` there are refused.
  - `query` {`result`, `view`, `query`, `sort`, `limit`, `offset`,
    `id`}: `nvn query`.
  - `estimate` {`a`, `b`, `args`}: `nvn estimate`.
  - `parse` {`a`, `settings`, `args`}: `nvn parse` on one side, as
    short text like `compare`. By default it returns `nvn parse
    --brief` with 5 diagnostics; `settings` (`options`, `params` or
    `all`) returns `nvn parse --settings` with at most 20 settings per
    list instead. `args` asks for more (`--max-settings`,
    `--max-diagnostics`, `--library`); `--json`, `--tree` and
    `--sections` there are refused. `structuredContent` gives
    `exit_code` (REQ-CLI-032).
  - `help` {`topic`, `arg`}: `agents`, `fields`, `codes`, a command,
    `results` and `jobs` (the reference pages of the skill),
    `resources`.
- **REQ-CLI-032** `nvn mcp` MUST also serve the tool `parse`, which
  describes one netlist without comparing (summary, or its settings),
  answering as `nvn parse`. The tools are listed in the order `compare`,
  `query`, `parse`, `trace`, `estimate`, `help`; `trace` {`a`, `nodes`,
  `depth`, `args`} is specified in [trace](trace.md#mcp-and-agent-skill)
  (REQ-CLI-041).
- The server gives short instructions (compare once, then query;
  estimate large inputs; parse to look at one netlist), the tools in a fixed order, and results with
  `resultType: "complete"` (`ttlMs` and `cacheScope` on `tools/list` and
  `server/discover`). A usage, input or internal error of a command is a
  tool result with `isError: true` and the message (without the `Run
  'nvn help …'` line); an unknown tool, an argument the tool's schema
  does not name, an unknown method or protocol version (`-32022`, with
  the supported versions) are JSON-RPC errors. A message that is not a
  JSON object (`null`, a number), lacks `jsonrpc` or `method`, or has an
  id that is neither a string nor a number is an invalid request
  (`-32600`); notifications get no answer; batches are refused.

## Errors and help for scripts and AI agents

nvn is often driven by scripts and AI agents, which read every byte nvn
prints and pay for it. Errors are short and machine-readable, and help is
given on request, by topic.

- **REQ-CLI-026** Every usage error MUST end with a code in brackets
  (`CLI-E-USAGE`, `CLI-E-UNKNOWN-OPTION`, `CLI-E-MISSING-VALUE`,
  `CLI-E-VALUE`, `FLT-E-QUERY`), like input errors (`IN-E-NOT-FOUND`);
  an unknown long option suggests the closest one (`unknown option
  --jsn (did you mean --json?)`).
- `--error-format json`, or `NVN_ERROR_FORMAT=json`, writes each line nvn
  writes on standard error as one JSON object:
  `{"severity", "code", "message", "location"}` (`code` and `location`
  when known; the `Run 'nvn help …'` lines and the start-up banner are
  left out, and JSON lines such as `--progress json` pass unchanged). A line
  `nvn: …` is an error (a warning when it says so), a diagnostic keeps
  its severity, a log line of the text handler its level (`level=WARN`
  is a warning), and any other line (a note such as `Using options from
  ./nvn.toml`) is `info`. Data on standard output does not change.
  `--strict` fails with `IN-E-STRICT`.
- `nvn help fields` prints the query language in a few lines and the
  field names of each view; `nvn help fields VIEW` (`devices`, `nets`,
  `caps`, `subckts`, `library`) each field of the view with its type and
  meaning. `nvn help codes [PREFIX]` prints the codes of the
  [diagnostics catalogue](../parsing/diagnostics.md#catalogue) that start
  with PREFIX (case ignored), one per line; the catalogue is generated
  from that table (`tools/gencodes`). `nvn schema` prints the JSON Schema
  of the result document ([exports](../reports/exports.md#json)).
- `nvn version --format json` prints `{"version"}`; `nvn presets list
  --format json` prints `{"default", "builtin", "user": [{"name",
  "description"}], "user_dir"}`.
- The help of `nvn compare`, `nvn parse` and `nvn query` starts with
  examples.
- **REQ-CLI-027** nvn MUST NOT leave a script or an agent waiting or
  guessing:
  - `nvn` without a command, when `NVN_NONINTERACTIVE` (any value but
    `0`, `false`, `no`), `CI` or `CLAUDECODE` is set and no
    interactive-only option is given (`--no-browser`, `--run`,
    `--window`…), does not start the interface, which would wait for a
    person until the idle timeout: it fails with `CLI-E-NONINTERACTIVE`
    (exit code 2) and names `nvn compare`. `NVN_NONINTERACTIVE=0` starts
    it anyway.
  - `--progress json` (`nvn compare`, `nvn parse`) writes on standard
    error one line `{"progress": {"stage", "files", "files_done",
    "bytes", "bytes_done", "elapsed_ms"}}` when a stage starts (`read A`,
    `read B`, the comparison stages, `classify`, `write`, `done`; `read`
    for `nvn parse`) and every 5 s while it runs; the counts are given
    while files are read, and the `done` line gives `exit_code`.
    Library comparisons report no stages yet.
  - When standard output is not a terminal, the version, CPU and memory
    lines that open the reports of `nvn compare` and `nvn parse` go to
    standard error, so that standard output holds the data alone
    (REQ-GEN-036 is still met). Release note: a script that read these
    lines on standard output must read standard error.
  - The most frequent codes have a hint, a short fix (`nvn help codes`
    prints it as `fix:`, `--error-format json` as `hint`); hints are
    given per code, never stored in each diagnostic.

## Options common to all modes

| Option | Meaning |
| --- | --- |
| `-a PATH`, `-b PATH` | Add an input path to side A / B (repeatable). |
| `--dialect-a D`, `--dialect-b D` | Force the dialect: `auto` (default), `spice`, `hspice`, `eldo`, `cdl`, `spectre`, `dspf`, `spef`. |
| `--top-a CELL`, `--top-b CELL` | Top cell (default: automatic, see [hierarchy](../comparison/hierarchy.md#top-cell-selection)). |
| `-I DIR`, `--include-path DIR` | Extra include search directory for both sides (repeatable). `--include-path-a`, `--include-path-b` for one side. |
| `-r`, `--recursive` | Scan input folders recursively. |
| `-D NAME=VALUE` | Override a top-level parameter on both sides (`--define-a`, `--define-b` for one side). |
| `-p`, `--preset NAME\|FILE` | Start from a preset ([presets](../config/presets-and-config.md)). |
| `--options FILE` | Load comparison options from a TOML file. |
| `--set KEY=VALUE` | Override one option, e.g. `--set tolerance=1%` (repeatable). |
| `--scope QUERY` | Scope filter: exclude what QUERY matches from the comparison (repeatable). |
| `--waivers FILE` | Waiver file ([waivers](../comparison/waivers.md)). |
| `--config FILE` | Use this config file instead of the default location. |
| `-j N`, `--jobs N` | Number of workers. `0` (default) = all cores allocated to the job (LSF slots, cgroup quota, affinity) — see [parallelism](../architecture/parallelism-and-resources.md#cpu-allocation). |
| `--memory-limit SIZE` | Memory limit (`120G`, `512M`); `auto` (default) detects it from cgroups and resource limits. |
| `-v`, `-q`, `--log-level L` | Verbosity (`error`, `warn`, `info`, `debug`). |
| `--log-file FILE` | Also write logs to a file. |
| `--error-format text\|json` | Write errors and warnings on standard error as text (default) or one JSON object per line (REQ-CLI-026). |

Interactive-only options: `--run`, `--no-browser`, `--browser CMD`,
`--window`, `--no-window` ([embedded window](embedded-window.md)),
`--port N`, `--host ADDR`, `--allow-remote`, `--idle-timeout DURATION`.
Using one of them with a sub-command is a usage error.

Options are GNU style: `--name VALUE`, `--name=VALUE`, `-j 4`, `-j4`,
grouped flags, options anywhere on the line, and `--` to end options. The
default log level is `warn`; `-v` selects `info` and `-q` `error`.

### Implementation status

Options of later milestones are unknown options. Since M7, every mode
reads the [configuration files](../config/presets-and-config.md):
`--config FILE` (all modes) replaces the user config, `--options FILE`
(`nvn`, `compare`, `parse`) replaces `./nvn.toml`, and `--preset` takes
built-in and user preset names or a preset file. `nvn parse` reads the
`[netlist]` settings of the user config and the options file. The
`jobs`, `memory_limit` and `idle_timeout` of the user config apply when
neither the option nor its environment variable is given. `nvn presets`
lists and prints presets.

Since M5 the interactive mode starts loading its inputs at once
(REQ-CLI-002), compares them when both are loaded with `--run`, and takes
the netlist and comparison options of `nvn compare` (`--dialect-a/-b`,
`--top-a/-b`, `-I`, `--include-path-a/-b`, `-D`, `--define-a/-b`,
`--set`, `--preset`, `--scope`, `-r`) as the session's initial values.

`nvn parse --json FILE --json-detail summary` writes, instead of the IR,
a `nvn.parse-summary/1` document whose size does not grow with the
inputs: `side`, the first `--max-diagnostics` entry `files` and `omitted_files`,
`includes` (count per status), the first `--max-diagnostics`
`unresolved_includes` (the include statements whose status is not `ok`)
and `omitted_unresolved_includes`, `subckts`, `elements` (count per kind, as written),
`top_elements`, `nets`, `models`, `params`, `stats`,
`diagnostic_counts` (per severity), the first `--max-diagnostics`
`diagnostics` (default 20, `0` all; messages cut to 200 bytes), `omitted_diagnostics` and
`diagnostics_not_stored` (REQ-CLI-024). `--json-detail differences` is a
usage error with `nvn parse`, and `--json-detail` without `--json` with
both commands; `--sections` ignores `--json-detail`.

`nvn parse` reads files of the six dialects (M2: the SPICE family; M3:
Spectre, DSPF, folders and parasitic reduction). A PATH may be a folder
([folder discovery](../input/sources.md#folders)). Its options, valid only
with `parse` until the other modes read netlists:

| Option | Meaning |
| --- | --- |
| `--json FILE` | Write the parsed netlist ([IR](../parsing/intermediate-representation.md)) as JSON; `-` writes it to stdout and the report is not printed. |
| `--tree` | Print only the include tree. |
| `--dialect D`, `--dialect-a D` | Force the dialect of the entry files. |
| `-I DIR`, `--include-path DIR`, `--include-path-a DIR` | User search directories, before `NVN_INCLUDE_PATH`. |
| `-D NAME=VALUE`, `--define-a NAME=VALUE` | Override a top-level parameter. |
| `--set netlist.KEY=VALUE` | Netlist reading option ([config](../config/presets-and-config.md#netlist-reading-options)): `title_line`, `include_once`, `max_include_depth`, `model_libraries`, `model_library_globs`, `duplicate_subckt`, `blackbox_cells`, `pin_swap`, `nmos_cells`, `pmos_cells`, `not_mos_cells`, `cdl_bang_is_global`, `scale`, `parasitic_resistors`, `min_cap`, `top_contributors`, `subnode_pattern`, `parasitic_name_patterns` (comma-separated) (also as `netlist.a.KEY`). |
| `-r`, `--recursive` | Scan folder paths recursively. |
| `--strict` | Exit code 3 when any warning or error is reported. |

The report lists every file with its dialect, confidence, top three
detection scores, size, line count and read mode; the include tree;
subcircuits with port and element counts; element counts per kind (as
written, before flattening); and the diagnostics as
`file:line:col: severity: message [CODE]`. A hidden `--chunk-size BYTES`
option lowers the chunk size for tests ([chunked parsing](../parsing/chunked-parsing.md#reading)).
The exit code is 3 when an entry file cannot be read or a folder holds no
netlist; a missing include is not fatal without `--strict`. Before parsing,
the memory pre-check may raise `RES-W-MEMORY`
([REQ-GEN-035](../architecture/parallelism-and-resources.md#memory-limit)).

`nvn compare` (M4) reads both sides with the options of `nvn parse`
(per side: `--dialect-a/-b`, `--include-path-a/-b`, `--define-a/-b`,
`--set netlist.a.KEY`/`netlist.b.KEY`; `-I`, `-D` and `--set
netlist.KEY` apply to both), plus `--top-a`, `--top-b`, `--preset` (the
four built-in presets; default *Schematic vs post-layout*), `--set
KEY=VALUE` for every [comparison option](../config/presets-and-config.md#comparison-options)
(lists as `a,b`; tables as `name=value` pairs separated by commas, with
`kind.name` keys for `param_aliases` and `param_defaults`, and
`model=param|param` for `ignore_params_for`), `--json FILE` (`-` for
standard output, which suppresses the summary), `--summary` /
`--no-summary`, `--max-differences`, `--max-diagnostics`,
`--no-diagnostics`, `--fail-on` and `--strict`. With `--fail-on any`,
capacitance pairs and nets whose [total resistance](../comparison/resistance.md)
is outside tolerance also count as differences.
`hierarchy = per_subckt` with a flat side is refused with a usage error
(`CMP-E-FLAT`, REQ-CMP-021). The comparison options (`--set`,
`--preset`, `--scope`) are also accepted by `nvn` without a command.
`--scope QUERY` (repeatable) adds a scope filter (M5); `--options`,
`--config`, `--waivers`, `--report`, `--csv`, `--csv-params LIST`,
`--view` and `--timestamps` since M7 ([exports](../reports/exports.md#implementation-notes-m7)). With `--waivers`, a missing
file is an input error (3) and an invalid one a usage error (2) naming
`file:line`; waived differences do not set the exit code; the summary
counts waived rows and lists stale and invalid waivers. `nvn --waivers
FILE` uses that file in the UI (it is created by the first *Mark as
expected*); without it, the default file of REQ-CMP-071 is used. The summary lists the
sides (entry file, dialects, top cell, device and net counts), the
topology verdict, device, net and capacitance counts, the first 20
differences, the settings line ([options and parameters](../comparison/options-and-parameters.md#outputs))
with the first 20 differing settings, and the first 20 warnings and
errors. `--max-differences N`
and `--max-diagnostics N` change these limits (`0`: no limit, a negative
or non-numeric value is a usage error), and `--no-diagnostics` replaces the
list of warnings and errors with one line that counts them
(`Diagnostics  N errors and warnings (hidden by --no-diagnostics)`); a truncated list ends with
`… K more (--max-differences 0 lists them all; see also --json)`. These
options change only the text summary, never the JSON, CSV or HTML
outputs nor the exit code, except that `--max-diagnostics` also limits
the diagnostics of `--json-detail summary` (REQ-CLI-024). When `--strict` fails (exit code 3), nvn
also writes `nvn: --strict: N errors and warnings in the inputs` to
standard error, so the reason is shown even when the summary hides the
diagnostics or is not printed.

## Environment variables

| Variable | Meaning |
| --- | --- |
| `NVN_BROWSER` | Browser command (see above). |
| `NVN_WINDOW`, `NVN_RUNTIME`, `NVN_WINDOW_GPU`, `NVN_WINDOW_DEVTOOLS` | [Embedded window](embedded-window.md#options-and-environment) mode, runtime and debugging switches; `NVN_WINDOW_TIMEOUT` its start-up timeout. |
| `NVN_INCLUDE_PATH` | Colon-separated extra include directories, appended after `-I`. |
| `NVN_JOBS` | Default for `--jobs`. |
| `NVN_MEMORY_LIMIT` | Default for `--memory-limit`. |
| `LSB_JOBID`, `LSB_MCPU_HOSTS`, `LSB_DJOB_HOSTFILE`, `LSB_HOSTS`, `LSB_DJOB_NUMPROC`, `LSB_MAX_NUM_PROCESSORS` | Read (never written) to find the cores allocated by LSF. |
| `XDG_CONFIG_HOME` | Base of the config directory (default `~/.config`). |
| `NO_COLOR` | Disable coloured terminal output. |
| `NVN_ERROR_FORMAT` | `json`: same as `--error-format json`. |
| `NVN_NONINTERACTIVE` | `1`: nvn runs in a script or an agent, `nvn` without a command does not start the interface (also when `CI` or `CLAUDECODE` is set); `0` starts it anyway (REQ-CLI-027). |

Netlist include paths may also reference environment variables
(`$PDK_ROOT/models.lib`), see [includes](../input/includes-and-libraries.md).

## Exit codes

| Code | Meaning |
| --- | --- |
| 0 | Success; in batch mode, no unwaived difference selected by `--fail-on`. |
| 1 | Batch mode: differences found. |
| 2 | Usage error (bad option, missing argument). |
| 3 | Input error (file not found, fatal parse error, include cycle, `--strict` warning). |
| 4 | Internal error. |
| 130 | Interrupted. |

- **REQ-CLI-007** Exit codes MUST follow this table in every mode.

## Help, completion and man page

- `nvn help`, `nvn --help`, `nvn <cmd> --help` print usage in English.
- Completion scripts for bash, zsh and tcsh, and a man page `nvn(1)`, are
  generated from the same option definitions and shipped in the release
  archive.
- Implementation (M8): `internal/cli/docs.go` builds both from the option
  table; `tools/gendocs` writes `share/man/man1/nvn.1` and
  `share/completions/{nvn.bash,_nvn,nvn.tcsh}` for `scripts/release.sh`.
  The bash script completes commands, options per command, help topics,
  the values of `--dialect-*`, `--log-level` and `--fail-on`, and paths;
  the zsh script loads the same function through `bashcompinit`. The
  tcsh script completes paths as the first argument (tcsh offers one list
  per position, and a netlist path is the common case), options, their
  values, help topics and `presets` actions. The
  user guide is served at `/docs` (`docs/user-guide`, rendered by
  `internal/guide`) and linked from the interface header and the man
  page.
