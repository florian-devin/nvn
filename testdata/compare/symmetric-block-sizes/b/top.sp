* the same blocks in the other order, one level lower
.model nch nmos level=1
.subckt cell p q wn=1u
M1 n0 n1 q q nch w=wn l=0.1u
R1 p n0 51k
.ends cell
.subckt wrap p q
X8 p q cell wn=6.8u
X9 p q cell wn=4u m=2
X10 p q cell wn=8.24u
.ends wrap
.subckt top io vss
X5 io vss wrap
.ends top
