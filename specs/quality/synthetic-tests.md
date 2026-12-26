# Synthetic netlist tests

> Status: Implemented
> Related: [testing strategy](testing.md), [matching](../comparison/matching.md),
> [reduction](../comparison/reduction.md)

The worst answer of a netlist comparison is "0 differences" between two
different circuits. Hand-written cases only show what their author thought
of. These tests draw random circuits, write them in every dialect, change
them in a known way and run `nvn compare` on the files:

1. the **same circuit** written, named, ordered or cut in another way must
   give zero differences;
2. a circuit with **one injected change** must give at least one difference.

They are in `internal/synth`: the generator and its oracle in the package,
the properties in its tests. Nothing else of nvn imports it.

## Parts

| Part | File | What it does |
| --- | --- | --- |
| Generator | `generate.go` | Random hierarchies: usual cells (inverter, sense amplifier, bit cell, RC ladder…), random cells, nested definitions, cell and global parameters with expressions, cell parameters that hide a global one, multipliers, black boxes, global nets, regular arrays. |
| Writers | `write.go` | `spice`, `hspice`, `eldo`, `cdl` and `spectre`, with random case, continuations, comments, number forms, spaces and included files. |
| Rewrites | `rewrite.go` | Changes that keep the circuit: order, permutable pins, names, parameters, defaults, flattening, new hierarchy, fingers, split capacitors and resistors. |
| Mutations | `mutate.go` | Injected changes: each parameter, model, polarity, a pin moved, nets crossed, shorted or opened, a device added, removed or duplicated, defaults, overrides, masters, port order. |
| Extractions | `extract.go`, `extractwrite.go` | Parasitic networks written in DSPF, SPEF and flat SPICE or Spectre, their rewrites and mutations. |
| Parasitics in cells | `parasitic.go` | Parasitic capacitors inside cells that are instantiated several times on the same nets, and one changed. |
| Libraries | `library.go` | Model libraries with corners, bins and macro-models, their rewrites and mutations. |
| Oracle | `oracle.go` | Whether two circuits are the same, and what the totals are. |

**The oracle does not use the comparison engine.** It flattens the
generated circuit itself and compares devices and nets by name when both
sides have the same names, or by a colour-refinement hash when they do not:
two circuits with different hashes are different. When an injected change
leaves the circuit the same (two equal nets exchanged) or stays within the
tolerance, the case is left out. For extractions, the oracle adds up the
capacitance of every net pair and the resistance of every net in integers,
and the totals printed by nvn must be those. A capacitor that moves between
two internal nets that nothing else reaches gives the same circuit with
other names ([REQ-CMP-067](../comparison/capacitance.md#cross-side-pairing)):
the case is left out too.

Tests run the command itself, in the process (`cli.Main`), as a user does.
Every result is also checked for what holds in any comparison: no
unexpected error or warning, an exit code that agrees with the counts, each
device in exactly one row.

## Properties

| Test | Property |
| --- | --- |
| `TestSameCircuitAcrossDialects` | One netlist in two dialects and two styles: zero differences. |
| `TestEquivalentRewrites` | Each rewrite, and several in a row: zero differences, in every preset and `net_names` mode. |
| `TestInjectedChanges`, `TestInjectedChangesRenamed` | Each mutation is reported, names kept or all changed. Without merges, the rows that differ are those of the devices changed. |
| `TestCellByCellSame`, `TestCellByCellChanges` | The same in per-subcircuit and all-cells modes. |
| `TestSidesExchanged` | B with A gives the verdict of A with B. |
| `TestWorkersSameResult` | `-j 1`, `-j 2` and `-j 8` give the same JSON. |
| `TestToleranceBoundary`, `TestIgnoredParameters` | Tolerances and `ignore_params` hide what they must and nothing else. |
| `TestResistorMerges`, `TestNamesNormalised` | `merge_series_r`, `merge_parallel_r`; path separators and bus bits. |
| `TestDetectedInputs` | The first two properties without forced dialects. |
| `TestExtractionFormats`, `TestExtractionRebuilt`, `TestExtractionChanges` | One extraction in two formats, cut in other pieces, or changed; totals are exact. |
| `TestSchematicAndExtraction` | A hierarchical schematic and its extraction have identical devices; a changed one is reported. |
| `TestParasiticsInCells`, `TestParasiticsInCellsChanged`, `TestParasiticCellOnOneSide` | The same totals through a hierarchy: exact when flattened, equal cell by cell, and a change in one cell is reported. |
| `TestSameLibrary`, `TestLibraryChanges` | Model libraries reordered with other bin numbers; each change is reported. |

## Known defects

A random test that hits a defect of nvn on every run finds nothing else.
Each defect found, until it is fixed, has:

- a line in `Known` (`known.go`). While it is there, the generator avoids
  the construct (`Avoid`), and draws it once the line is removed. The
  defects in `CaseOnly` are the exception: the generator never draws their
  construct, and their case is their only test. `TestKnownDefectsAvoided`
  checks that every defect is one or the other;
- its smallest case in `internal/synth/testdata/known-defects/<id>/`:
  `README.md` (expected, obtained, what the specification says), the two
  inputs, `args.txt` (one argument per line, the inputs last) and
  `want.txt` (`same` or `different`).

`TestKnownDefects` runs the cases. One that still fails is reported as
skipped, with the answer of nvn, so that it blocks nothing and stays
visible; `go test ./internal/synth -run TestKnownDefects -v` lists them,
and so does the summary of the nightly job. One that passes **fails the
test**: the change that fixes a defect must remove the line, which lets the
generator cover the construct, and move the case to `testdata/compare/`.
Some cases are limits that the specification states; they are listed too
when nvn answers "0 differences" for circuits that differ.

To reproduce a case by hand:

```sh
cd internal/synth/testdata/known-defects/<id>
nvn compare $(cat args.txt)
```

No defect is known at the moment: `Known` is empty and the folder
`known-defects` does not exist.

## Running

`go test ./internal/synth` draws the same circuits on every run. A failing
circuit is shrunk (cells, devices and parameters removed while it still
fails) and printed with both files, the options and the command that runs
it again.

| Variable | Effect |
| --- | --- |
| `NVN_SYNTH_SCALE=N` | N times more circuits. |
| `NVN_SYNTH_BASE=N` | First seed: other circuits. |
| `NVN_SYNTH_SEED=N` | One seed only. |
| `NVN_SYNTH_OUT=DIR` | Keep the files of the failing cases in `DIR`. |
| `NVN_SYNTH_KNOWN=1` | Generate the constructs of the known defects too; `=<id>` those of one defect, to check a fix. |

- **Pull requests**: a job runs the suite with fixed seeds, so that a
  change is never blocked by a circuit that nobody has seen. The run with
  the race detector draws far fewer circuits.
- **Nightly**: 40 times more circuits, with seeds taken from the date. A
  failure is a new defect or an oracle to correct: its files are uploaded
  as an artifact.

Inputs are a few kilobytes each (REQ-GEN-029).
