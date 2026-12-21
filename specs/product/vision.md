# Product vision

> Status: Draft
> Related: [glossary](glossary.md), [requirements](requirements.md), [roadmap](../roadmap.md)

## Problem

Circuit designers regularly need to know what changed between two netlists:

- a schematic netlist versus its post-layout extraction (PEX),
- revision N versus revision N+1 of a block,
- the same circuit exported for two simulators (for example Eldo and Spectre),
- a block before and after a PDK or library migration,
- two releases, corners or simulator exports of a PDK model library.

A textual `diff` is useless for this: instance names, net names, statement
order, hierarchy and formatting all differ, and a post-layout netlist adds
thousands of parasitic resistors and capacitors and splits each net into many
sub-nodes. LVS tools solve a related problem but are licence-bound, focused on
layout signoff, and do not compare two simulation netlists in different
dialects or report capacitance changes per net pair.

## Product

nvn is a local, offline tool that loads two netlists (A = **reference**,
B = **candidate**), normalises them, matches devices by **topology** and
parameters, and presents the differences in an interactive web UI opened in
Firefox, or writes them to report files in batch mode.

## Users

| User | Typical question |
| --- | --- |
| Analog / mixed-signal designer | "Did layout change any transistor size? Which nets gained the most capacitance?" |
| Layout engineer | "Which devices are missing or extra in my extraction?" |
| CAD / methodology engineer | "Do the Eldo and Spectre netlists of this IP describe the same circuit?" |
| Verification engineer | "Fail the regression if the netlist changed outside tolerance." |

## Goals

1. **Any-to-any dialects.** Compare HSPICE, Eldo, Spectre, CDL/SPI, DSPF and
   generic SPICE netlists against each other, with all includes resolved.
2. **Topology-aware.** Pair devices by connectivity, type, model and
   parameters; equal names help but are never required.
3. **Parasitic-aware.** Fold parasitic sub-nodes, merge parallel devices and
   compare capacitance per net pair.
4. **Powerful filtering.** Find any subset of devices, nets or differences by
   name, type, model, net, parameter value or size of difference, with a query
   language and facet controls.
5. **Zero friction, offline.** One static binary; `nvn` opens Firefox; no
   internet, no installation of runtimes, no licence server.
6. **Fast at post-layout sizes, up to 100 GB.** Billions of parasitic elements
   are valid input. nvn uses every CPU core allocated to the job (LSF) and
   stays within its memory limit (see [performance](../architecture/performance.md)
   and [parallelism and resources](../architecture/parallelism-and-resources.md)).
7. **Scriptable.** A batch mode produces HTML/CSV/JSON reports and an exit
   code suitable for CI.
8. **Model libraries.** Compare two SPICE model libraries section by
   section: corner parameters, model cards and bins, macro-models
   ([model library comparison](../comparison/model-libraries.md)).

## Non-goals (v1)

- Simulating circuits or evaluating device models (model cards are compared
  as declared, never evaluated as I–V curves).
- Liberty (`.lib` timing and power libraries of standard cells).
- Replacing LVS signoff (no layout geometry, no ERC).
- Editing or writing netlists.
- Verilog, EDIF, Verilog-A/AMS bodies, encrypted model content.
- Multi-user server deployment. nvn serves one user on one machine.
- Windows and macOS. The code should stay portable, but only Linux is
  supported and tested.

## Primary use cases

- **UC-1 Schematic vs post-layout.** A = CDL or HSPICE schematic netlist,
  B = Spectre or DSPF extraction. Expect same topology after folding
  parasitics; review size changes and net-pair capacitance.
- **UC-2 Revision compare.** A and B in the same dialect, hierarchical.
  Review per-subcircuit differences.
- **UC-3 Cross-simulator check.** A = Eldo, B = Spectre of the same IP.
  Expect identical circuits after unit and alias normalisation.
- **UC-4 Regression gate.** `nvn compare` in CI with a preset and waivers;
  non-zero exit code on unexpected differences.
- **UC-5 Investigation.** Load one or two netlists and use filters to explore
  devices, parameters and includes, even without a comparison.
- **UC-6 Library migration.** A and B are two releases (or two simulator
  exports) of a PDK model library. Review which corners, section
  parameters, model cards and bins changed, and gate the release in CI.

## Success criteria

- UC-1 on a 1-million-element extraction completes in under one minute on a
  typical workstation and the UI stays responsive.
- On a netlist compared with a randomly renamed and reordered copy of itself,
  nvn reports zero differences.
- A user can express "all NMOS under `XI3` whose `w` changed by more than 5 %"
  in a single filter.
- Inside `bsub -n 64`, nvn uses exactly 64 cores; inside a plain `bsub`, one
  core, with no slowdown on small netlists.
- A 100 GB extraction can be compared in an LSF job of 64 cores and 500 GB of
  memory on one host (demonstrated by scaling measurements, not by a 100 GB
  test).
