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
| `--fail-on any\|topology\|never` | Which unwaived differences give exit code 1 (default `any`: device differences, capacitance pairs and net resistances outside tolerance). |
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

## Inspecting one netlist

`nvn parse PATH...` reads one side and prints the files with their
detected dialect, the include tree, the subcircuits, the devices per kind
and the diagnostics. `--tree` prints only the include tree; `--json FILE`
writes everything that was read (`--json-detail summary`: only the
files, unresolved includes, counts and the first diagnostics). Use it to check include paths and dialect
detection before comparing.

`nvn parse --sections models.lib` reads a SPICE or Spectre model library
the way a library comparison does: it lists every section (`.lib tt` …
`.endl`, Spectre `section`) with its counts of parameters, models, bins,
families, subcircuits, encrypted blocks and Verilog-A includes, the files
the sections reach, and the diagnostics of each section. It also says
whether the input is detected as a library, and why.
