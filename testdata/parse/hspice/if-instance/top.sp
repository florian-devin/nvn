* if per instance
.param tech=1
.subckt cell a b mode=1
.param k=5
.if (tech==2)
R1 a b 1
.elseif (mode==1)
.param k=2
R2 a b k
.if (tech==1)
R3 a b 3
.endif
.else
R4 a b k
.endif
R5 a b 5
.ends
X1 x y cell
X2 x y cell mode=2
