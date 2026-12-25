* schematic of the pair flat_sch / flat_dspf: latch and NAND2
.subckt top d ck ckb en y vdd vss
mn1 d ck x vss nch w=1u l=0.1u
mp1 d ckb x vdd pch w=1u l=0.1u
mp2 q x vdd vdd pch w=1u l=0.1u
mn2 q x vss vss nch w=1u l=0.1u
mp3 x q vdd vdd pch w=0.1u l=1u
mn3 x q vss vss nch w=0.1u l=1u
mp4 y q vdd vdd pch w=1u l=0.1u
mp5 y en vdd vdd pch w=1u l=0.1u
mn4 y q k vss nch w=1u l=0.1u
mn5 k en vss vss nch w=1u l=0.1u
.ends
