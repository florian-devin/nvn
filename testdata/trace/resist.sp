* the value of a parasitic resistor is an undefined parameter
.subckt top a y vdd vss
m1 y:1 a:1 vss vss nch w=1u l=1u
m2 y:1 a:1 vdd vdd pch w=1u l=1u
r_1 y:1 y 'rundef*2'
r_2 a a:1 1
.ends
