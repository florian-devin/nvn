* blocks that only differ by the width of an inner device
.model nch nmos level=1
.subckt leaf io vss wn=1u
R1 io n0 51k
M1 n0 n1 vss vss nch w=wn l=0.1u
.ends leaf
.subckt top io vss
X1 io vss leaf wn=8.24u
X2 io vss leaf wn=4u m=2
X3 io vss leaf wn=6.8u
.ends top
