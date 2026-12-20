Spectre options keep their statement name (`opts1`, `opts2`); `reltol` is
defined twice: `PAR-I-OVERRIDDEN`. Spectre `search` is kept but not applied.
The `.option post` of a `simulator lang=spice` part has dialect `spice`.
Parameters of the `tt` section are marked `library` with their section;
`vdd` is redefined there with another value, which raises
`PAR-I-OVERRIDDEN` because one of its definitions is in the netlist.
