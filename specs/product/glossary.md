# Glossary

> Status: Draft
> Related: [vision](vision.md)

Terms are used with these meanings across the whole specification and code
base. Code identifiers SHOULD use the same words.

| Term | Meaning |
| --- | --- |
| **Side** | One of the two inputs of a comparison. **A** is the *reference*, **B** the *candidate*. |
| **Netlist** | Everything loaded for one side: entry files, included files, definitions and diagnostics. |
| **Entry file** | A file the user gave (directly or via a folder) as opposed to a file reached through an include. |
| **Dialect** | The syntax family a file is written in: `spice`, `hspice`, `eldo`, `cdl`, `spectre`, `dspf`, `spef`. See [dialects](../parsing/dialects/). |
| **Statement** | One logical netlist line after joining continuation lines. |
| **Subcircuit** (cell) | A named, reusable definition with ports (`.subckt`/`subckt`). |
| **Top cell** | The subcircuit (or the implicit top level) chosen as the root of the comparison. |
| **Element** | Any statement that instantiates something: a primitive device or a subcircuit instance. |
| **Device** | A primitive element: MOSFET, resistor, capacitor, inductor, diode, BJT, JFET, source, controlled source, or a black box. |
| **Instance** | An element whose master is a subcircuit (`X` lines in SPICE). |
| **Master** | What an element instantiates: a model name, a primitive, or a subcircuit name. |
| **Model** | A named device model (`.model`/`model`), or a model name referenced by a device even if its definition is not loaded. |
| **Model card** | The parameters of a model as written in its `.model`/`model` statement. |
| **Model library** | A file or set of files defining models, usually organised in library sections. |
| **Library section** (corner) | A named part of a model library (`.lib tt` … `.endl`, Spectre `section tt`), selected with `.lib path tt`. |
| **Bin**, **bin family** | Models `nch.1`, `nch.2`, … each valid for a box of geometry: L and W (`lmin`…`wmax`) in planar technologies, L and fin count (`nfinmin`/`nfinmax`) in FinFET ones; together they form the family `nch`. |
| **Library comparison** | Comparison mode for two model libraries ([model libraries](../comparison/model-libraries.md)); its result units are **library rows** (section, param, model, family, subckt, encrypted, ahdl). |
| **Device kind** | Normalised classification of a device: `nmos`, `pmos`, `res`, `cap`, `ind`, `diode`, `bjt`, `jfet`, `vsrc`, `isrc`, `ctrl`, `mutual`, `blackbox`, `other`. See [device classification](../parsing/device-classification.md). |
| **Terminal** (pin) | A connection point of a device or instance. |
| **Pin role** | The meaning of a terminal for a device kind, e.g. `d`, `g`, `s`, `b` for MOSFETs. |
| **Permutable pins** | Pins that may be swapped without changing the circuit (MOS source/drain, the two pins of R/C/L). |
| **Net** | An electrical node. Each net has a name in its scope. |
| **Port** | A net that is part of a subcircuit's interface. |
| **Global net** | A net visible in every scope (`.global`, `global`, names ending in `!` in some dialects). |
| **Ground aliases** | Net names treated as the same ground net (default `0`, `gnd`, `gnd!`, `vss`, configurable). |
| **Sub-node** | A node created by extraction that belongs to a net, e.g. `BL:3` or `BL#3`. |
| **Parasitic element** | A resistor, capacitor or inductor created by extraction rather than drawn by the designer. |
| **Black box** | A subcircuit treated as a leaf device: its body is not flattened (undefined cells, PDK macro-models, user-listed cells). |
| **Flattening** | Replacing every instance by the content of its subcircuit, recursively, producing hierarchical paths. |
| **Hierarchical path** | The dotted path of instance names leading to an element, e.g. `XI3.M0`. |
| **Reduction** | A transformation that merges equivalent elements (parallel MOS, series R, caps per net pair) or removes negligible ones. |
| **Folding** | Collapsing the parasitic resistor network of a net so that all its sub-nodes become that net. |
| **Anchor** | A net whose correspondence between A and B is known before topology matching (by name, port or global). |
| **Matching** | Building the correspondence between A and B devices and nets. |
| **Device pair** | The result unit for devices: an A device, a B device, or both, with a status. |
| **Net pair** | The result unit for nets: an A net and/or a B net, with the method that paired them. |
| **Cap pair** | The result unit for capacitance: an unordered pair of nets with total capacitance on each side. |
| **Status** | Classification of a pair: `identical`, `mismatch`, `a-only`, `b-only`, `waived`. |
| **Tolerance** | The maximum relative difference under which two numeric parameter values are considered equal. |
| **Waiver** | A user decision that a given difference is expected; waived differences do not fail a run. |
| **Preset** | A named, saved set of comparison options. |
| **Scope filter** | A filter applied *before* comparison: excluded items are not compared at all. |
| **View filter** | A filter applied *after* comparison: it only hides rows in the UI or exports. |
| **Facet** | A filter control showing the value counts of one field (status, device kind…). |
| **Worker** | One of the parallel execution slots nvn uses; there are as many as CPU cores allocated to the job. |
| **Slot** | LSF's unit of CPU allocation (`bsub -n 16` allocates 16 slots). |
| **Chunk** | A fixed-size byte range of a file, parsed independently by one worker. |
| **Streaming reduction** | Folding parasitic resistors and summing parasitic capacitors while parsing, without storing each element. |
| **Diagnostic** | A warning or error produced while loading or comparing, with a code and a source location. |
| **PEX** | Parasitic extraction; its output netlist contains parasitic elements. |
| **DSPF** | Detailed Standard Parasitic Format: SPICE syntax plus `*\|` structured comments describing nets and sub-nodes. |
| **CDL** | Circuit Description Language: a SPICE variant used for LVS, usually in `.cdl`/`.spi`/`.sp` files. |
