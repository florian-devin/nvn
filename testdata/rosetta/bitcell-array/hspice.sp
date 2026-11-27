* 6T bit cell, 2 x 2 array (HSPICE)
.model nch nmos level=54
.model pch pmos level=54
.subckt bitcell bl blb wl vdd vss
M1 q qb vss vss nch w=0.2u l=0.05u
M2 qb q vss vss nch w=0.2u l=0.05u
M3 q qb vdd vdd pch w=0.1u l=0.05u
M4 qb q vdd vdd pch w=0.1u l=0.05u
M5 bl wl q vss nch w=0.15u l=0.05u
M6 blb wl qb vss nch w=0.15u l=0.05u
.ends bitcell
X00 bl0 blb0 wl0 vdd 0 bitcell $ row 0
X01 bl1 blb1 wl0 vdd 0 bitcell
X10 bl0 blb0 wl1 vdd 0 bitcell
X11 bl1 blb1 wl1 vdd 0 bitcell
.end
