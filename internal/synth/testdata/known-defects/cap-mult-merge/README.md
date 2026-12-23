# A capacitor with m=2 is not equal to two capacitors in parallel

- **Expected**: 0 differences: both sides hold 2 × 10 fF between `a` and `b`, and `merge_caps` is on.
- **Obtained**: 1 mismatch: `Σc 10f → 20f, m 2 → 1`. A capacitor that is alone is not rewritten to c × m.
- **Specification**: reduction.md#4-merge-capacitors-per-net-pair: "one device whose `c` is the sum of `c × m`".
