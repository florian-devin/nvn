# A parasitic capacitor whose m is a parameter of its cell is ignored

- **Expected**: a difference: 10 fF × 2 against 10 fF × 8.
- **Obtained**: 0 differences, exit code 0, with the warning `EXPR-W-UNDEFINED` (capacitor ignored).
- **Specification**: REQ-CMP-060 (ΣC = Σ c × m) and REQ-PAR-022 (an expression sees the parameters of its cell).
