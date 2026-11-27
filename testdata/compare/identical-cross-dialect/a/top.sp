* hspice
.global vdd
.param wp=2u
.model nch nmos level=54
.model pch pmos level=54
.subckt inv a y w=1u
mp y a vdd vdd pch w='2*w' l=0.1u
mn y a 0 0 nch w=w l=0.1u
.ends
.subckt top in out
x1 in mid inv w=1u
x2 mid out inv w='wp'
rload out 0 1MEG
.ends
