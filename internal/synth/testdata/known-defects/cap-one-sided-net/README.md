# 80 fF to a net that A does not have are not a difference

- **Expected**: a difference: total capacitance goes from 1 fF to 81 fF.
- **Obtained**: 0 differences, exit code 0. The pairs are listed with an unmatched net and never count as outside tolerance.
- **Specification**: capacitance.md says so ("the net difference is reported in the Net mapping view"), but unmatched nets do not count as differences either: a limit of the specification.
