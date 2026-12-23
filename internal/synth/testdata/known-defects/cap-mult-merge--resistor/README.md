# A resistor with m=2 is not equal to two resistors in parallel

- **Expected**: 0 differences with `merge_parallel_r`.
- **Obtained**: 1 mismatch: `m 2 → 1` and another resistance.
- **Specification**: reduction.md#6-merge-parallel-resistors: `r = 1 / Σ(m / rᵢ)`.
