* T-switch NMOS: in -g- x -g- out ; x to vss by enb
.subckt top in en enb z vdd vss
m1 in en x vss nch w=1u l=0.1u
m2 x en out vss nch w=1u l=0.1u
m3 x enb vss vss nch w=1u l=0.1u
mp z out vdd vdd pch w=1u l=0.1u
mn z out vss vss nch w=1u l=0.1u
.ends
