# Cell by cell, a whole instance is dropped as a shorted device

- **Expected**: instance `x2` and the transistor in it are on B only: one difference.
- **Obtained**: 0 differences, exit code 0. Compared flat, the difference is reported.
- **Specification**: reduction.md#3-shorted-devices is about devices such as layout dummies; an instance of a cell with devices to other nets is not one.
