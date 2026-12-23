# CDL: the substrate net given by $SUB= is not compared

- **Expected**: the substrate of `r1` moves from `vdd` to `vss`: one connection difference.
- **Obtained**: 0 differences, exit code 0.
- **Specification**: cdl.md: `$SUB=net` is stored as an extra pin `sub`.
