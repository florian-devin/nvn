# lib-subckt

Macro-model subcircuits compared cell by cell in each section
(REQ-CMP-087): `nch_rf` gains a gate-drain capacitor in B (topology, both
sections) and its gate resistor follows `rgate`, raised in `ff` only;
`pch_rf` is A-only; `nch_esd` gains a bulk port in B (ports differ).
