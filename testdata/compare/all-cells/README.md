No top cell (REQ-CMP-022): both sides are cell libraries whose cells are
not instantiated by a top cell (`buf` instantiates `inv`, nothing
instantiates `buf`, `nand2`, `old` or `tie`), and no cell is named like
the file. Every subcircuit is compared with the subcircuit of the same
name, with the default `hierarchy`: `inv` and `buf` identical, `nand2` one
mismatch (`MN1` w), `old` a-only, `tie` b-only; `CMP-I-ALL-CELLS` for A and
B.
