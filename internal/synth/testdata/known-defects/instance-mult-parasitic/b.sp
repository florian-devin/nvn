* routing cell in eight
.subckt route a b
c_par1 a b 10f
.ends
.subckt top a b
x1 a b route m=8
r1 a b 1k
.ends
