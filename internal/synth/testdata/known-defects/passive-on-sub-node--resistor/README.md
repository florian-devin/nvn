# DSPF: the value of a designed resistor is not compared

- **Expected**: resistor `re1` goes from 100 to 300 ohm: one difference.
- **Obtained**: 0 differences, exit code 0, with the warning `CMP-W-FOLD-MERGES-NETS`: the resistor is kept as a parasitic device whose value is not compared.
- **Specification**: as in passive-on-sub-node.
