* a: HSPICE test bench of an RC divider
.option reltol=1e-3 post probe method=gear runlvl=5
.option abstol=1e-12
.option abstol=1e-13
.temp 27
.lib 'models.lib' tt
.param vdd=0.8 r1=1k
.param extra=1
.subckt div in out vss
R1 in out r1
R2 out vss 2k
.ends
X1 a b 0 div
.end
