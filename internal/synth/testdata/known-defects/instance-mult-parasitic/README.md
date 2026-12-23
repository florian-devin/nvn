# The multiplier of an instance does not reach its parasitic capacitors

- **Expected**: 20 fF against 80 fF between `a` and `b`: one net pair outside the tolerance.
- **Obtained**: 0 differences, exit code 0, and a total of 10 fF on both sides. The transistors of the cell do get the `m` of the instance.
- **Specification**: capacitance.md, REQ-CMP-060: every capacitor of the net pair adds `c × m`; the multiplier of an instance applies to all that its cell holds.
