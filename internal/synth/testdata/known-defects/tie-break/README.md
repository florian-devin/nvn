# Two symmetric devices written in another order are crossed

- **Expected**: 0 differences: only the order of the two devices and the names of internal nets change.
- **Obtained**: 2 connection differences. `ma1` is paired with `mb2` by source order while the nets `bl` and `blb` are paired by name in the same pass.
- **Specification**: REQ-CMP-041 (MUST report zero differences in `auto` and `ports` modes).
