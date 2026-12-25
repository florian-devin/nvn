* sample and hold: q is switched to the storage node c, coupled to a driven net
.subckt top en d z vdd vss
m1 q en c vss nch w=1u l=0.1u
m2 z q vss vss nch w=1u l=0.1u
m3 z q vdd vdd pch w=1u l=0.1u
c1 c d 1p
.ends
