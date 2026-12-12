# 0008. Model libraries compared by key, in a mode of their own

> Status: Proposed
> Date: 2026-12-12

## Context

Users need to compare two SPICE model libraries (PDK releases, corners, the
same library exported for two simulators). A library has no circuit: it is
a set of sections (corners), each made of parameters, model cards,
macro-model subcircuits and sometimes encrypted blocks. Most sections reach
the same shared files and differ only by a few parameters, so the value of
a model parameter depends on the section it is read in. Bins are often
re-numbered or re-cut between releases.

nvn already reads these files (sections, includes, models), evaluates
expressions, compares parameters with tolerances, applies waivers and
filters rows with one query language. Its matching, however, pairs devices
by topology, which means nothing for a list of model cards.

## Decision

- Library comparison is a **mode** of the existing comparison
  (`compare_mode = libraries`), chosen automatically when both sides are
  libraries, and run by the same engine, run store, API, exports and UI
  shell.
- Items are paired by **key**: section name (with `section_map`), then
  model, parameter or cell name (with `model_map`, `cell_map`), and for
  bins the **range** (`lmin`…`wmax` in planar libraries, `nfinmin`/
  `nfinmax` in FinFET ones) instead of the bin number; bins with equal
  ranges on one side fall back to bin-number order and an ordinal.
  Coverage of each bin family is compared as an area.
- Values are **evaluated per section**: each file is parsed once per side,
  each section is a reading of those files with its own parameters.
- Parameter comparison, tolerances, reclassification, waivers, the query
  language and exports are reused; library results get their own row kinds
  and views (*Models*, *Sections*).
- Macro-model subcircuits are compared with the existing cell-by-cell
  comparison (all-cells mode), section by section.

## Alternatives considered

- **Textual diff of library files.** Breaks on formatting, statement order,
  includes and corner parameters; cannot tell that `vth0='0.42+dvth_n'`
  changed in `ff` only.
- **Models as devices in the topology graph.** A model card has no nets;
  the graph would be a set of isolated vertices and matching would reduce
  to name pairing with extra cost.
- **A separate `nvn libdiff` tool with its own UI.** Duplicates loading,
  run management, filtering, waivers and exports, and loses the model-card
  check inside netlist comparisons.
- **Comparing model behaviour (I–V curves).** Needs the model equations of
  every model family and version, i.e. a simulator; out of scope
  ([vision](../product/vision.md#non-goals-v1)).
- **Pairing bins by number.** Simple, but a re-cut family then shows every
  bin as changed, while users care whether the covered geometry and the
  parameters for a given geometry changed.

## Consequences

- The Load screen, results shell, API and exports learn a second result
  shape; views that need a circuit (Capacitance, Net mapping) are hidden in
  library mode.
- Re-binned families give one-sided bin rows plus an identical coverage
  row, which is less precise than comparing parameters at every geometry
  but needs no model evaluation.
- Section-independent values must be shared between sections to keep
  memory proportional to distinct values.
- Netlist comparisons gain an optional `model_changed` flag that reuses the
  model-card diff.
