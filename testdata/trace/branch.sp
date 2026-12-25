* fill: on a parasitic capacitor, and on a transistor only when opt=1, a parameter of the cell
.subckt top a y vdd vss opt=0
m1 y a vss vss nch w=1u l=1u
m2 y a vdd vdd pch w=1u l=1u
c_1 y fill:1 1f
.if (opt==1)
m3 fill a vss vss nch w=1u l=1u
.endif
.ends
