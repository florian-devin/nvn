* power mux: y = vdda when s=0, vddb when sb=0
.subckt top s sb z vdda vddb vss vdd
mp1 y s vdda vdd pch w=1u l=0.1u
mp2 y sb vddb vdd pch w=1u l=0.1u
mp3 z y vdd vdd pch w=1u l=0.1u
mn3 z y vss vss nch w=1u l=0.1u
.ends
