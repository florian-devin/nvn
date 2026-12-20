Simulator options and global parameters compared between an HSPICE and a
Spectre deck of the same divider (REQ-CMP-100…103): an option paired by
`option_map` (runlvl → errpreset) and waived, an ignored option (`prob*`),
a flag on one side (`post`), an overridden option (`abstol`), text values
compared without case (`method`), the temperature from `.temp` and from
Spectre options, a global parameter mismatch (`vdd`), a waived A-only
parameter with `expect` (`extra`), and a parameter defined in a model
library on A but in the netlist on B (`dvt`, row with `library`); the
other library parameter (`tox`) is not compared.
