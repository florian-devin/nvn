# DSPF: the value of a designed capacitor is lost

- **Expected**: capacitor `ce1` goes from 100 fF to 300 fF: one difference.
- **Obtained**: 0 differences, exit code 0, with warnings `EXPR-W-UNDEFINED` (value "" could not be evaluated; capacitor ignored) and `DSPF-W-MISSING-INSTANCE`.
- **Specification**: dspf.md: R, C and L of the instance section are designed; REQ-PAR-035 makes them parasitic because their pin nodes hold the delimiter.
