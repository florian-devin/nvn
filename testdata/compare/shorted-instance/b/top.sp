* two instances, one with its two ports on b
.subckt sw a b
m1 a b 0 0 nch w=1u l=1u
.ends
.subckt top a b
x1 a b sw
x2 b b sw
.ends
