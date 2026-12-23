# Black boxes do not match when their port names differ in case

- **Expected**: 0 differences: SPICE names have no case.
- **Obtained**: 2 differences: the black box is on A only and on B only.
- **Specification**: normalization.md: names compare without case when a side is of the SPICE family.
