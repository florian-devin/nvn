# Two nets of a flattened netlist are merged

- **Expected**: the gate of `m1` and the drain of `m3` moved to the other net: two connection differences.
- **Obtained**: 0 differences. `c1` makes nvn read `x1.n1` and `x1.n2` as sub-nodes 1 and 2 of one net `x1`, for the transistors too, without a warning.
- **Specification**: REQ-CMP-010 and REQ-CMP-031 forbid merging two named nets; the default `subnode_pattern` (REQ-PAR-035) makes them sub-nodes.
