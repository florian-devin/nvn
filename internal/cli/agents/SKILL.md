---
name: nvn
description: Compare two circuit netlists (SPICE, CDL, Spectre, DSPF, SPEF) with the nvn command line, device by device, net by net, capacitance and resistance. Use to compare a schematic with an extracted layout or two netlist versions, and to read an nvn result.
---
# nvn for agents

nvn compares netlist A (often a schematic) with netlist B (often an
extracted layout). A and B are each a file or a folder. Output is short by
default: ask for details only when you need them.

## Rules
- Never run `nvn A B` or `nvn` alone: that opens a user interface. Use
  `nvn compare`.
- Compare once into a result file, then query it. Do not compare again to
  see other rows.
- Inputs over about 1 GB: run `nvn estimate A B` first and submit the
  `bsub` line it prints.

## Workflow
1. `nvn compare A B --json result.json --json-detail differences`
   prints a bounded summary (20 differences, 20 diagnostics at most).
   Exit code: 0 same, 1 differences, 2 usage error, 3 input error,
   4 internal error.
2. `nvn query result.json` lists 20 device differences;
   then `nets`, `caps`, `subckts` or `diagnostics` as the view:
   `nvn query result.json nets`.
3. Narrow down: `nvn query result.json devices 'type:nmos delta>5%'
   --sort delta:desc`; page with `--offset`; one row in full:
   `--id N`.
4. On an error, the code is in brackets: `nvn help codes CODE` gives its
   meaning, and often a fix.

Add `--error-format json` to read errors as JSON lines, and
`--format json` to `nvn query` for JSON rows. With MCP, `nvn mcp` serves
the same steps as tools (compare, query, estimate, help).

## Frequent options of nvn compare
- `-p "Schematic vs schematic"` (default: Schematic vs post-layout; also
  Post-layout vs post-layout, Cross-simulator).
- `--set tolerance=1%`, `--set KEY=VALUE` (keys: `nvn help compare`).
- `--top-a CELL`, `--top-b CELL`; `-I DIR` include path; `-r` folders.
- `--waivers FILE` expected differences; `--scope QUERY` excludes rows.

## On demand
- `nvn help fields [VIEW]`: query language and fields.
- `nvn help agents results`: result views, JSON detail levels, exit codes.
- `nvn help agents jobs`: cores, memory, LSF, progress.
- `nvn help compare`: every option (long).
- `nvn schema`: the full JSON Schema (large, rarely needed).
