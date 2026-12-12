# conditional

Both sections include `models.inc`, whose `.if` takes a different branch in
each: `fast` gets `nch` with `vth0=0.38` and the extra file
`fast_extra.inc` (model `nch_hv`); `slow` gets `nch` with `vth0=0.46` and
does not reach `fast_extra.inc`.
