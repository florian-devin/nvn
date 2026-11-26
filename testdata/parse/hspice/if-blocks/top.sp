* if
.param corner=2
.if (corner==1)
R1 a b 1
.elseif (corner==2)
R2 a b 2
.else
R3 a b 3
.endif
.if (unknown > 0)
R4 a b 4
.else
R5 a b 5
.endif
.if (corner < 1)
.if (1)
R6 a b 6
.endif
.endif
