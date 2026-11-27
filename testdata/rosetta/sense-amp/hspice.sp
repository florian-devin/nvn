* latch sense amplifier (HSPICE)
.model nch nmos level=54
.model pch pmos level=54
.subckt sa bl blb se pre vdd vss
M1 bl blb s vss nch w=1u l=0.1u
M2 blb bl s vss nch w=1u l=0.1u
M3 bl blb vdd vdd pch w=0.5u l=0.1u
M4 blb bl vdd vdd pch w=0.5u l=0.1u
M5 s se vss vss nch w=2u l=0.1u $ enable
M6 bl pre vdd vdd pch w=0.5u l=0.1u
M7 bl pre blb vdd pch w=0.5u l=0.1u
.ends
X0 bl blb se pre vdd 0 sa
.end
