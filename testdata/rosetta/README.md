# Rosetta set

The same small circuits written by hand in every schematic dialect
(`spice.cir`, `hspice.sp`, `eldo.cir`, `cdl.cdl`, `spectre.scs`), and
extracted variants (`extracted.dspf`, `extracted.scs`) with sub-nodes and
coupling capacitors (specs/quality/testing.md#fixtures).

`go test ./internal/parse -run TestRosetta` checks that:

- every schematic file of a circuit parses without warnings or errors to
  the same IR once names are compared without case and source locations
  are ignored (subcircuits, ports, parameters, elements with their kinds,
  nodes, masters, values and parameters, model kinds);
- every extracted variant parses without warnings or errors, has only its
  designed devices as elements, all of them on named nets after folding,
  and the parasitic totals listed below.

The comparison of schematic and extracted variants (the documented
differences) is a compare golden test from milestone M4.

| Circuit | Schematic | Extracted variant | Expected parasitics of the variant |
| --- | --- | --- | --- |
| `inv-chain` | `inv` subcircuit, three instances | `extracted.dspf`: flat DSPF, 6 MOS on `*\|I` pins | 6 parasitic R folded; pairs `{n1, VSS}` 0.30f, `{n1, n2}` 0.05f (coupling), `{n2, VSS}` 0.25f, `{out, VSS}` 0.20f |
| `sense-amp` | 7 MOS | `extracted.scs`: Spectre, `c_` and `R_par_` names, `:` sub-nodes | 4 parasitic R folded; pairs `{bl, blb}` 0.913f, `{bl, vss}` 0.40f, `{blb, vss}` 0.40f |
| `bitcell-array` | `bitcell` subcircuit, 2 × 2 array | — | — |
| `rc-ladder` | 4 R, 4 C | — | — |
