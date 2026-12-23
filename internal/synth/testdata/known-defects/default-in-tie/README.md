# A default written on one device swaps parallel devices

- **Expected**: `l1` is `la` and `l2` is `lb`: 0 differences, as `m=1` is the default.
- **Obtained**: `l1` is paired with `lb` and `l2` with `la`: two false value differences, exit code 1.
- **Specification**: matching.md breaks ties by "the sum of relative differences of compared parameters". `match.Distance` adds one for each parameter written on one side only, even a default or a layout parameter that is not compared, which outweighs the value.
