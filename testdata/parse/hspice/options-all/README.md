Every option is kept, flags included (`probe`, `list`), with its line, in
reading order across the include (REQ-PAR-060). `.temp` with several values
is one definition of `temp`. An option inside `.subckt` is kept with its
subcircuit. `reltol` and `vdd` are defined twice with different values (the include
is read where it stands, so `vdd=0.8` of line 8 is the last one):
`PAR-I-OVERRIDDEN` at the last definition (REQ-PAR-062); `method` is repeated
with the same value (case ignored), which raises nothing.
