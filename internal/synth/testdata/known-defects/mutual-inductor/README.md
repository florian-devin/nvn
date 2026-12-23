# Mutual inductances are not compared by what they couple

- **Expected**: `k1` couples `l1` with `l3` and not with `l2`: one difference.
- **Obtained**: 0 differences, exit code 0.
- **Specification**: device-classification.md lists `K` as a device of kind `mutual` whose nodes are two inductor names; nothing says that they are not compared.
