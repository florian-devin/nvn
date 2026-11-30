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

`go test ./internal/cli -run TestRosettaCompare` compares every pair of
schematic files of a circuit (no difference) and each extracted variant
with `spice.cir`: `inv-chain/extracted.dspf` has one difference, the
first pull-up `MX1/M1` is 1u wide instead of 2u (`w 2u → 1u`), and 4
capacitance pairs on side B only (0.80f in total); `sense-amp/extracted.scs`
has identical devices and 3 capacitance pairs on side B only (1.713f).

| Circuit | Schematic | Extracted variant | Expected parasitics of the variant |
| --- | --- | --- | --- |
| `inv-chain` | `inv` subcircuit, three instances | `extracted.dspf`: flat DSPF, 6 MOS on `*\|I` pins | 6 parasitic R folded; pairs `{n1, VSS}` 0.30f, `{n1, n2}` 0.05f (coupling), `{n2, VSS}` 0.25f, `{out, VSS}` 0.20f |
| `sense-amp` | 7 MOS | `extracted.scs`: Spectre, `c_` and `R_par_` names, `:` sub-nodes | 4 parasitic R folded; pairs `{bl, blb}` 0.913f, `{bl, vss}` 0.40f, `{blb, vss}` 0.40f |
| `bitcell-array` | `bitcell` subcircuit, 2 × 2 array | — | — |
| `rc-ladder` | 4 R, 4 C | — | — |
