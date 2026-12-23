# Many small capacitors are dropped before they are added up

- **Expected**: a difference: 12 × 9 aF = 0.108 fF between `a` and `b`, ten times `min_cap`.
- **Obtained**: 0 differences: `min_cap` (0.01 fF in the default preset) drops the capacitors one by one before the sum of the net pair.
- **Specification**: reduction.md#2-small-capacitors says "dropped before aggregation": a limit of the specification.
