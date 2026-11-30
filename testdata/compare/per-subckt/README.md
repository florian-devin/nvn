Per-subcircuit mode (REQ-CMP-021): cells are compared pairwise with their
child instances as black boxes. `inv` is paired with `inverter` through
`cell_map` and its ports are anchored by position; `nand2` has one resized
transistor; `tie` is used only in B; `spare` is defined but unused in A.
Expected: `top` differs (the extra `X4` instance), `inv ↔ inverter`
identical, `nand2` one mismatch, `tie` b-only, `spare` unused.
