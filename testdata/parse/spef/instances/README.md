SPEF instances (REQ-DIA-015): each instance named in `*I` records becomes
a black-box element of the design cell, listed in order of first record;
its master is the `*D` cell of one of its pins (`NAND2`) or `spef_cell`;
each master is an empty cell of the design cell whose ports are the pins
of all its instances in natural order (`A B Y`), or `D G S` for MOS-like
pins; a pin an instance never names connects to a node of its own
(`x1/u1:B`).
