* pseudo-NMOS NOR2 (y), footless domino (d), level shifter (q), split-gate tri-state (t)
.subckt top a b clk in inb p n z vdd vddh vss
mp1 y vss vdd vdd pch w=1u l=1u
mn1 y a vss vss nch w=1u l=0.1u
mn2 y b vss vss nch w=1u l=0.1u
mp2 d clk vdd vdd pch w=1u l=0.1u
mn3 d a vss vss nch w=1u l=0.1u
mp3 q qb vddh vddh pch w=1u l=0.1u
mn4 q in vss vss nch w=1u l=0.1u
mp4 qb q vddh vddh pch w=1u l=0.1u
mn5 qb inb vss vss nch w=1u l=0.1u
mp5 t p vdd vdd pch w=1u l=0.1u
mn6 t n vss vss nch w=1u l=0.1u
.ends
