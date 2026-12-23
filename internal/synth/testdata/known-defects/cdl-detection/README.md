# A .cdl file with $W= and $L= is read as SPICE

- **Expected**: the width of `r1` goes from 1u to 3u: one difference.
- **Obtained**: 0 differences, exit code 0: the file is taken for SPICE ("assumed"), where `$W=1u` is a comment. With `--dialect-a cdl --dialect-b cdl` the difference is reported.
- **Specification**: format-detection.md#algorithm: `.cdl` is a weak hint and `$W=` is not a marker.
