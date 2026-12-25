* reconvergence, no loop: y=nand(b,c), b=!a, c=!a
.subckt top a y vdd vss
mp1 b a vdd vdd pch w=1u l=0.1u
mn1 b a vss vss nch w=1u l=0.1u
mp2 c a vdd vdd pch w=1u l=0.1u
mn2 c a vss vss nch w=1u l=0.1u
mp3 y b vdd vdd pch w=1u l=0.1u
mp4 y c vdd vdd pch w=1u l=0.1u
mn3 y b x vss nch w=1u l=0.1u
mn4 x c vss vss nch w=1u l=0.1u
.ends
