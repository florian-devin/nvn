* level shifter input inverter on an internal rail vana; the output inverter on vdd/vss
.global vana
.subckt top a z vdd vss
mp1 y a vana vana pch w=1u l=0.1u
mn1 y a vss vss nch w=1u l=0.1u
mp2 z y vdd vdd pch w=1u l=0.1u
mn2 z y vss vss nch w=1u l=0.1u
.ends
