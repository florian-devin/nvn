# Input netlists

## Files and folders

Each side takes files, folders, or both:

```bash
nvn top.cir pex_out/                         # a file and a folder
nvn -a top.cir -a models.inc -b pex_out/     # several paths for side A
```

A **folder** is searched for netlist files (`-r` searches sub-folders). The
entry files are the ones that no other file includes; included files are
read through their include statements. Files compressed with gzip
(`.gz`) are read directly.

## Dialects

nvn reads seven dialects and detects each file's dialect from its content:

| Dialect | Typical files |
| --- | --- |
| `spice` | Generic SPICE (`.cir`, `.sp`) |
| `hspice` | HSPICE netlists and libraries |
| `eldo` | Eldo / Calibre xRC SPICE output |
| `cdl` | CDL from LVS (`.cdl`, `*.PININFO`, `$[model]`) |
| `spectre` | Spectre native syntax (`.scs`), including `simulator lang` switches |
| `dspf` | Detailed Standard Parasitic Format extractions (`.dspf`, `.dspf.gz`) |
| `spef` | Standard Parasitic Exchange Format, IEEE 1481 (`.spef`, `.spef.gz`) |

When detection is wrong, force the dialect: `--dialect-a hspice`,
`--dialect-b dspf` (or in the interface, per side).

## Includes and libraries

`.include`, `.inc`, `.lib file section`, Spectre `include` and
`ahdl_include` are followed. A relative path is searched, in order, next to
the including file, in the directories given with `-I DIR` (both sides) or
`--include-path-a/-b DIR`, then in `NVN_INCLUDE_PATH`. Paths may use
environment variables (`$PDK_ROOT/models/top.lib`).

Model libraries are read for their declarations only (models and
subcircuit names) by default: large PDK libraries cost little. A missing
include is reported on the Load screen with the path that was tried; add a
search directory and the side is read again.

## Parameters

`-D NAME=VALUE` overrides a top-level parameter on both sides
(`--define-a`, `--define-b` for one side). Expressions in quotes or braces
are evaluated with the netlist's parameters; numbers take SPICE suffixes
(`420n`, `1.5u`, `5meg`; in Spectre, `M` is mega).

Conditional blocks (`.if`, Spectre `if`) in a subcircuit are chosen for each
instance when they depend on its parameters. A cell compared on its own
(per-subcircuit mode, libraries) uses its default parameters: the warning
`ELAB-W-CONDITION` says when branches were left out. A model, a function or
a nested subcircuit defined in such a branch is used by every instance:
`PAR-W-CONDITION` says so.

### Parameters typed on the Load screen

When a netlist uses parameters defined elsewhere (`C1 a b '1p*number'`),
type their values in a *Parameters* box of the Load screen:

- *Parameters for both sides*, under the two side cards;
- *Parameters of A* / *Parameters of B*, in each side card.

One `name = value` per line is enough (`number = 1`); netlist statements
(`.param`, `.option scale`) are accepted as written. The text is read
before the side's netlist, as if written at the start of its files: the
side's own box wins over the box for both sides, and a definition in the
netlist itself wins over both. *Apply* (or Ctrl+Enter) reads the loaded
sides again.

Without values, such parameters are reported as warnings and compared as
text; when two values differ only by a factor (`1p*number` against
`2p*number`) the difference is still shown in percent (+100 %).

## Extraction outputs

Parasitic resistors and capacitors of an extraction are not compared one by
one: while the file is read, resistor networks are **folded** into the net
they belong to and capacitors are **aggregated** per net pair. DSPF net
sections, sub-node names such as `net:12` or `net#3`, and the resistor
network itself tell nvn which net a parasitic node belongs to. Memory
therefore does not grow with the number of parasitic elements.

### SPEF files

A SPEF file holds the parasitic network of every net of one cell (its
`*DESIGN`), but no devices. nvn reads it as that cell, with the `*PORTS`
as ports, and builds one black-box instance per instance named in the
`*I` pin records (its cell is the `*D` driving cell when the file gives
one). Name maps, units and `min:typ:max` triplets (the typical value is
used) are handled; a coupling capacitor that both nets list is counted
once. Reduced nets (`*R_NET`) and hierarchical SPEF are not supported.
Compare a SPEF file with another SPEF or DSPF extraction of the same cell
to review net-pair capacitance and per-net resistance; combining a SPEF
file with the schematic netlist of the same cell on one side is not
supported yet.

The designed devices of the extraction (its transistors, and the resistors
and capacitors that are real devices) are compared with the schematic.
