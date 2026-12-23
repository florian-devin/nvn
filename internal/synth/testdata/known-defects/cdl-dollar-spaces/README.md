# CDL: $W = 1u is ignored

- **Expected**: the width of `r1` goes from 1u to 3u: one difference.
- **Obtained**: 0 differences, exit code 0. `$W=1u` without spaces is read.
- **Specification**: cdl.md does not say that spaces are refused; they are accepted around the `=` of the other parameters.
