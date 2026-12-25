* NMOS pass gates in series, bit cell, comparator, tri-state bus
.subckt top in g1 g2 wl bl blb inp inn clk a b ena enb bus vdd vss
m1 in g1 t1 vss nch w=1u l=0.1u
m2 t1 g2 out vss nch w=1u l=0.1u
mz1 z out vss vss nch w=1u l=0.1u
mz2 z out vdd vdd pch w=1u l=0.1u
mq1 q qb vss vss nch w=1u l=0.1u
mq2 q qb vdd vdd pch w=1u l=0.1u
mq3 qb q vss vss nch w=1u l=0.1u
mq4 qb q vdd vdd pch w=1u l=0.1u
mq5 bl wl q vss nch w=1u l=0.1u
mq6 blb wl qb vss nch w=1u l=0.1u
* strong-arm comparator
mk1 op clk vdd vdd pch w=1u l=0.1u
mk2 on clk vdd vdd pch w=1u l=0.1u
mk3 op on vdd vdd pch w=1u l=0.1u
mk4 on op vdd vdd pch w=1u l=0.1u
mk5 op on dp vss nch w=1u l=0.1u
mk6 on op dn vss nch w=1u l=0.1u
mk7 dp inp tail vss nch w=1u l=0.1u
mk8 dn inn tail vss nch w=1u l=0.1u
mk9 tail clk vss vss nch w=1u l=0.1u
* two tri-state inverters on a bus
mi1 enab ena vss vss nch w=1u l=0.1u
mi2 enab ena vdd vdd pch w=1u l=0.1u
mi3 enbb enb vss vss nch w=1u l=0.1u
mi4 enbb enb vdd vdd pch w=1u l=0.1u
mt1 bus a u1 vss nch w=1u l=0.1u
mt2 u1 ena vss vss nch w=1u l=0.1u
mt3 bus a u2 vdd pch w=1u l=0.1u
mt4 u2 enab vdd vdd pch w=1u l=0.1u
mt5 bus b u3 vss nch w=1u l=0.1u
mt6 u3 enb vss vss nch w=1u l=0.1u
mt7 bus b u4 vdd pch w=1u l=0.1u
mt8 u4 enbb vdd vdd pch w=1u l=0.1u
.ends
