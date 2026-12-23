* one instance
.subckt sw a b
m1 a b 0 0 nch w=1u l=1u
.ends
.subckt top a b
x1 a b sw
.ends
