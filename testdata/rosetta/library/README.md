# Library Rosetta

One small model library (two sections `tt` and `ff`, a binned family
`nch`, a model `pch` and a macro-model wrapper `nch_rf`) written in
`hspice` (`hspice.lib`), `eldo` (`eldo.lib`) and `spectre`
(`spectre.scs`), each section including a card file of its dialect. Every
pair compares as libraries with zero differences (REQ-CMP-080…086):
HSPICE and Eldo `nmos level=54` is the Spectre `bsim4` family, bins are
paired by range whatever their order, and values written with other
suffixes or as expressions compare by value. The macro-model subcircuit
`nch_rf` is compared cell by cell in each section with no difference
(REQ-CMP-087).
