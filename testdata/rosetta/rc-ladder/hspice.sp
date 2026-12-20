* RC ladder (HSPICE)
.option reltol=1e-4
.temp 27
.subckt ladder in out gnd
R1 in n1 1k
C1 n1 gnd 1p
R2 n1 n2 r=1k $ named value
C2 n2 gnd 1p
R3 n2 n3 1k
C3 n3 gnd 1p
R4 n3 out 1k
C4 out gnd 1p
.ends
X1 a b 0 ladder
.end
