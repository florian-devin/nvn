# lib-bin-no-range

Bin `nch.2` of B does not write `wmax`, which the other bins of its
family write: it takes the default (unbounded), raises `LIB-W-BIN-NO-
RANGE` and still pairs by range with A `nch.2`, which writes the BSIM
default `wmax = 1` (unbounded too) (REQ-CMP-085).
