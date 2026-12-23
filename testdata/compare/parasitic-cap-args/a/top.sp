* extraction with a multiplier
.subckt cell a b k=2
m1 a b a a nch w=1u l=1u
c1 a:1 b:1 10f m='k'
.ends
.subckt top a b
x1 a b cell
.ends
