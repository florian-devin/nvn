# lib-ahdl

Verilog-A includes give `ahdl` rows keyed by library path and compared by
the SHA-256 of the file (REQ-CMP-088): `diode.va` differs, `res.va` is
the same, `extra.va` is found in B only (mismatch, `LIB-W-AHDL-NOT-FOUND`
on A). The Spectre `pragma protect` block is the same on both sides.
