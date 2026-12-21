Capacitors whose values use an undefined name are merged, paired and
compared per common factor (REQ-CMP-066): `3*number` against `5*number`
is 3 → 5, parallel capacitors add up, `m=2*number` is a factor too, a
different factor is never compared, and known names of an expression are
replaced by their values (`k*number` with `k=3` and `k=5`, REQ-PAR-025).

Also: names defined by an undefined name (`k='3*number'`), parameters of
the top cell, arguments of `v()` kept as written, numbers inside a factor
within the tolerance (`3+number`, `3.003+number`) and a zero multiple.
