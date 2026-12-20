* every option is kept (REQ-PAR-060), the last one wins (REQ-PAR-062)
.option post=2 probe method=gear
.options reltol=1e-3
+ scale=1e-6 runlvl=5
.option list
.temp 0 27 125
.inc 'opts.inc'
.param vdd=0.8
.subckt inv a y vdd vss
.option ingold=2
MN1 y a vss vss nch w=1 l=0.1
.ends inv
X1 in out vdd 0 inv
.end
