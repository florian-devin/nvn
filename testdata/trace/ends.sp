* ends of paths: ring of stack nets, dangling branch, reset storage node, global rail behind a switch
.global vsw
.subckt top a b c y q r z vdd vss
mp1 y a vdd vdd pch w=1u l=0.1u
mp2 y b vdd vdd pch w=1u l=0.1u
mn1 y a n1 vss nch w=1u l=0.1u
mn2 n1 b vss vss nch w=1u l=0.1u
mn3 n1 c n2 vss nch w=1u l=0.1u
cn1 n1 vss 1f
mr1 q a s1 vss nch w=1u l=0.1u
mr2 s1 b s2 vss nch w=1u l=0.1u
mr3 s2 c q vss nch w=1u l=0.1u
mc1 r a top vss nch w=1u l=0.1u
mc2 top b z vss nch w=1u l=0.1u
cs top vss 1p
mh vsw c vdd vdd pch w=9u l=0.1u
mg w a vsw vdd pch w=1u l=0.1u
mk w a vss vss nch w=1u l=0.1u
.ends
