* switch of model sw_fast
.subckt top a b c d
s1 a b c d sw_fast
r1 a b 1k
.ends
.model sw_fast sw ron=1 roff=1meg
.model sw_slow sw ron=1k roff=1g
