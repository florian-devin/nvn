# CDL: $[model] after a named value is read as part of the value

- **Expected**: 0 differences: `r=1k` and `1k` are the same value.
- **Obtained**: the error `PAR-E-SYNTAX` (invalid expression "1k $[rppoly]") and 2 differences.
- **Specification**: cdl.md: `$[model]` gives the model of an R, C, L or D line.
