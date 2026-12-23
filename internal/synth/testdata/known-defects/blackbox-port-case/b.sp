* upper case
.subckt pad P0 P1
.ends
.subckt top a b
m1 a b a a nch w=1u l=1u
x1 a b pad
.ends
