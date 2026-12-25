* NAND4, NOR4, AOI/OAI, a bridge gate, a gate with fingers
.subckt top a b c d e y1 y2 y3 y4 y5 vdd vss
ma1 y1 a n1 vss nch w=1u l=0.1u
ma2 n1 b n2 vss nch w=1u l=0.1u
ma3 n2 c n3 vss nch w=1u l=0.1u
ma4 n3 d vss vss nch w=1u l=0.1u
ma5 y1 a vdd vdd pch w=1u l=0.1u
ma6 y1 b vdd vdd pch w=1u l=0.1u
ma7 y1 c vdd vdd pch w=1u l=0.1u
ma8 vdd d y1 vdd pch w=1u l=0.1u
mb1 y2 a p1 vdd pch w=1u l=0.1u
mb2 p1 b p2 vdd pch w=1u l=0.1u
mb3 p2 c p3 vdd pch w=1u l=0.1u
mb4 p3 d vdd vdd pch w=1u l=0.1u
mb5 y2 a vss vss nch w=1u l=0.1u
mb6 y2 b vss vss nch w=1u l=0.1u
mb7 y2 c vss vss nch w=1u l=0.1u
mb8 y2 d vss vss nch w=1u l=0.1u
* bridge: neither series nor parallel
mc1 y3 a x1 vss nch w=1u l=0.1u
mc2 x1 b vss vss nch w=1u l=0.1u
mc3 y3 d x2 vss nch w=1u l=0.1u
mc4 x2 e vss vss nch w=1u l=0.1u
mc5 x1 c x2 vss nch w=1u l=0.1u
mc6 y3 a q1 vdd pch w=1u l=0.1u
mc7 y3 b q2 vdd pch w=1u l=0.1u
mc8 q1 d vdd vdd pch w=1u l=0.1u
mc9 q2 e vdd vdd pch w=1u l=0.1u
mc10 q1 c q2 vdd pch w=1u l=0.1u
* (a | b) & c, two fingers on c
md1 y4 a r1 vss nch w=1u l=0.1u
md2 y4 b r1 vss nch w=1u l=0.1u
md3 r1 c vss vss nch w=1u l=0.1u
md4 vss c r1 vss nch w=1u l=0.1u
md5 y4 a s1 vdd pch w=1u l=0.1u
md6 s1 b vdd vdd pch w=1u l=0.1u
md7 y4 c vdd vdd pch w=1u l=0.1u
* dummy, always off
md8 y4 vss vss vss nch w=1u l=0.1u
* inverter with a designed capacitor
me1 y5 y4 vss vss nch w=1u l=0.1u
me2 y5 y4 vdd vdd pch w=1u l=0.1u
c1 y5 y4 cmim 10f
.ends
