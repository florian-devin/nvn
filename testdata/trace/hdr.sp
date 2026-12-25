* power-gated inverters on vddsw
.subckt top a c slp z vdd vss
mh vv slp vdd vdd pch w=9u l=0.1u
mp1 y a vv vdd pch w=1u l=0.1u
mn1 y a vss vss nch w=1u l=0.1u
mp2 y2 c vv vdd pch w=1u l=0.1u
mn2 y2 c vss vss nch w=1u l=0.1u
mp3 z y vdd vdd pch w=1u l=0.1u
mn3 z y2 vss vss nch w=1u l=0.1u
.ends
