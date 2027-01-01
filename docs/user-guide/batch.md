# Batch mode and CI

`nvn compare` runs the whole comparison without a browser, prints a summary
and writes reports:

```bash
nvn compare sch.cdl pex.dspf --preset "Schematic vs post-layout" \
    --waivers waivers.toml --report out/report.html --json out/result.json
```

| Option | Meaning |
| --- | --- |
| `--report FILE` | Self-contained HTML report. |
| `--json FILE` | Full result as JSON (`-` for standard output). |
| `--json-detail summary\|differences\|all` | What `--json` writes: everything (`all`, default), only the rows that differ (`differences`), or the counts without any row (`summary`, a few kilobytes). |
| `--csv DIR` | One CSV file per table (`devices.csv`, `capacitance.csv`, `nets.csv`, `subcircuits.csv`). |
| `--view QUERY` | Export only the device rows that match a query (CSV, HTML report and JSON). |
| `--waivers FILE` | Apply a waiver file. |
| `--fail-on any\|topology\|never` | Which unwaived differences give exit code 1 (default `any`: device differences, capacitance pairs and net resistances outside tolerance, and differing simulator options or global parameters). |
| `--strict` | Treat warnings (missing include, unknown statement) as input errors. |
| `--summary` / `--no-summary` | Print the text summary (default on). |
| `--max-differences N` | List at most N differences in the summary (default 20; `0` lists them all). |
| `--max-diagnostics N` | List at most N errors and warnings in the summary (default 20; `0` lists them all). |
| `--no-diagnostics` | Do not list the errors and warnings in the summary (one line still counts them). |
| `--timestamps` | Add the date to the reports (off: identical inputs give identical files). |

All options of the interactive mode that describe the netlists and the
comparison (`-I`, `-D`, `--dialect-a/-b`, `--top-a/-b`, `--preset`,
`--options`, `--set KEY=VALUE`, `--scope`) work the same way.

## Exit codes

| Code | Meaning |
| --- | --- |
| 0 | No unwaived difference selected by `--fail-on`. |
| 1 | Differences found. |
| 2 | Usage error (unknown option, invalid option file). |
| 3 | Input error (file not found, fatal parse error, `--strict` warning). |
| 4 | Internal error. |
| 130 | Interrupted. |

## In a CI job or an LSF batch job

Commit the options and waivers next to the design, and run:

```bash
bsub -n 16 -R "span[hosts=1]" -o compare.log \
  nvn compare --options nvn.toml --waivers waivers.toml \
    --fail-on topology --report report.html sch.cdl pex/
```

`./nvn.toml` is read automatically when it exists in the working
directory. Results do not depend on the number of cores: the JSON output is
byte-identical for identical inputs and options.

## Looking into a saved result

`nvn query` reads a result written with `--json`, a page at a time,
without comparing again:

```bash
nvn compare sch.cdl pex.dspf --json result.json --json-detail differences
nvn query result.json                               # the first 20 differences
nvn query result.json devices 'type:nmos delta>5%' --sort delta:desc
nvn query result.json devices --id 123              # one row in full
nvn query result.json nets 'net:BL*' --offset 20
nvn query result.json diagnostics INC-E
```

The views are `devices` (or `library`), `nets`, `caps`, `subckts` and
`diagnostics`; the query is the one of the matching view of the
interface. `--format json` prints JSON, `--limit` and `--offset` page
the rows.

## Scripts and AI agents

- `--error-format json` (or `NVN_ERROR_FORMAT=json`) writes errors and
  warnings on standard error as one JSON object per line, each with its
  code (`nvn help codes PREFIX` explains a code).
- `nvn help fields [VIEW]` lists the fields of the query language.
- `nvn schema` prints the JSON Schema of the `--json` result.
- `nvn version --format json` and `nvn presets list --format json`.
- `--progress json` reports each stage on standard error, so that a long
  run is not taken for a stuck one.
- `nvn estimate A B` sizes the job before you submit it: devices and
  nets per side, cores, the expected peak memory and time, the memory
  to request and a `bsub` line ready to copy, from the file sizes alone
  (`--format json` for scripts). The values are calibrated on measured
  runs, not bounds; included files are not followed.
- `nvn mcp` serves nvn to an agent that speaks the Model Context
  Protocol: register `{"command": "nvn", "args": ["mcp"]}` as a server;
  its tools are `compare`, `query`, `parse` (one netlist: a short report,
  or its options and parameters), `trace` (what drives a net),
  `estimate` and `help`. The last netlist traced stays in memory for 5
  minutes, so the next `trace` calls answer without reading it again
  (about 1.4 GB for a 100 MB netlist with 1 million transistors); it is
  read again when a file changes.
- In CI or an agent (`CI`, `CLAUDECODE` or `NVN_NONINTERACTIVE=1`), `nvn`
  without a command does not open the interface; use `nvn compare`.

## Inspecting one netlist

`nvn parse PATH...` reads one side and prints the files with their
detected dialect, the include tree, the subcircuits, the devices per kind
and the diagnostics. `--tree` prints only the include tree; `--json FILE`
writes everything that was read (`--json-detail summary`: only the
files, unresolved includes, counts and the first diagnostics). Use it to check include paths and dialect
detection before comparing. `--brief` prints a short report (entry
files, top cell candidates, counts and the first diagnostics) whose size
does not depend on the netlist.

`nvn parse --settings top.cir` lists the simulator options (`.option`,
flags such as `post`, `.temp`, Spectre `options` statements) and the
global parameters (`.param`, Spectre `parameters`) with their effective
value and `file:line`; a setting defined several times shows its earlier,
overridden definitions under it (the last definition is the one used).
Repeated `.option xa_cmd="…"` commands add up: each has its own line, in
deck order (`"cumulative": true` in JSON), and none is overridden.
`--settings options` or `--settings params` lists one kind; each list
shows at most 50 settings (`--max-settings N`, `0` for all). Parameters
read from model library files (PDK corner sections) are only counted
unless `--library` is given. With `--json FILE` the same is written as a
`nvn.parse-settings/1` document.

```bash
nvn parse --settings pex.scs
nvn parse --settings params --library top.sp
```

## Finding what drives a net

`nvn trace PATH --node NET` finds what drives a net of one netlist, from
the way its transistors are connected. It needs no cell names, so custom
gates work too. `--depth N` walks back through the inputs:

```bash
nvn trace top.cdl --node "ctlp<3>" --depth 2
nvn trace pex.dspf --node XI3/out --node XI4/out --devices
```

```
supplies: vdd | vss

ctlp<3> = !XSAR.ctlpb<3>    INV
XSAR.ctlpb<3> = !(XSAR.seq<4> & dout<3>)    NAND2
not expanded: XSAR.seq<4>, dout<3>
```

- A pass gate is shown with its controls and the net on its other side:
  `pass <-> d when ck=1 (N) or ckb=0 (P)`. It conducts both ways, so the
  other net may be the source or a load.
- A tri-state, dynamic or ratioed stage shows when it pulls up and down.
- Check the `supplies` line: they are found by name. `--supply`,
  `--ground` and `--not-supply` correct it, for example for a reference
  (`--supply vrefp`).
- nvn does not simulate: it says what can drive the net, not its value.
- `--json FILE` writes everything, `--devices` lists the transistors with
  their line.

## Model library sections

`nvn parse --sections models.lib` reads a SPICE or Spectre model library
the way a library comparison does: it lists every section (`.lib tt` …
`.endl`, Spectre `section`) with its counts of parameters, models, bins,
families, subcircuits, encrypted blocks and Verilog-A includes, the files
the sections reach, and the diagnostics of each section. It also says
whether the input is detected as a library, and why.
