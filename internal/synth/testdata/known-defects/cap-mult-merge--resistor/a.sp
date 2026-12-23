* one resistor with a multiplier
.subckt top a b
m1 a b a a nch w=1u l=1u
r1 a b rppoly 1k m=2
.ends
