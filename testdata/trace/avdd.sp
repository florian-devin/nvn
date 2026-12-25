* inverter on avdd/avss, gates on vdd/vss with an input named vdd_ok
.subckt top a c vdd_ok z z2 vdd vss avdd avss
mp1 y a avdd avdd pch w=1u l=0.1u
mn1 y a avss avss nch w=1u l=0.1u
mp2 z y vdd vdd pch w=1u l=0.1u
mn2 z y vss vss nch w=1u l=0.1u
mp3 w vdd_ok vdd vdd pch w=1u l=0.1u
mp4 w c vdd vdd pch w=1u l=0.1u
mn3 w c k vss nch w=1u l=0.1u
mn4 k vdd_ok vss vss nch w=1u l=0.1u
mp5 z2 w vdd vdd pch w=1u l=0.1u
mn5 z2 w vss vss nch w=1u l=0.1u
.ends
