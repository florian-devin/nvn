# The model of a switch is not compared

- **Expected**: `s1` uses `sw_fast` on one side and `sw_slow` on the other: one difference.
- **Obtained**: 0 differences, exit code 0. The model is read as a fifth net, which nothing else uses. The same with `O`, `T`, `U` and `Z` devices; the masters of Spectre are compared.
- **Specification**: matching.md puts the model key in the label of every device; device-classification.md gives these devices kind `other` and does not say that their model is lost.
