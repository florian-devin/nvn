# SPEF without its ground capacitance is equal to SPEF with it

- **Expected**: a difference: total capacitance goes from 121 fF to 1 fF.
- **Obtained**: 0 differences, exit code 0: the ground of a SPEF file is a net only through its capacitors, so B has no ground net.
- **Specification**: as in cap-one-sided-net.
