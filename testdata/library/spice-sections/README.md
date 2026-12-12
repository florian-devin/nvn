# spice-sections

The example of `specs/comparison/model-libraries.md`, side A: sections `tt`
and `ff` each set `dvth_n` and include the same model file. Both sections
list `all.spice`, which is parsed once; each section has its own copy of
the three models (two bins of family `nch`) and its own value of `dvth_n`.
The side is a library: sections and no element outside them.
