* inverter chain (HSPICE)
.option post probe
.param wn=1u
.model nch nmos level=54
.model pch pmos level=54
.subckt inv a y vdd vss w=1u
M1 y a vdd vdd pch w='2*w' l=0.1u $ pull-up
M2 y a vss vss nch w='w' l=0.1u   $ pull-down
.ends inv
X1 in n1 vdd 0 inv w='wn'
X2 n1 n2 vdd 0 inv w=2u
X3 n2 out vdd 0 inv
.end
