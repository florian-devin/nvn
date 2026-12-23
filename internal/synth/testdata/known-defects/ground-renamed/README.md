# A bulk that leaves ground for a floating net is not a difference

- **Expected**: the bulk of `m1` is disconnected from ground: one connection difference.
- **Obtained**: 0 differences: net `0` has no counterpart on B, so it is paired by topology with the floating net `nopen`.
- **Specification**: matching.md: "nets that are anchors on one side but have no counterpart are matched by topology like any other net": a limit of the specification, risky for ground, globals and ports.
