.if (corner == 1)
.model nch nmos level=54 vth0=0.38
.include 'fast_extra.inc'
.else
.model nch nmos level=54 vth0=0.46
.endif
