* The same library revised: nand2 resized, old removed, tie added
.subckt nand2 a b y vdd vss
MP1 y a vdd vdd pch w=1u l=0.1u
MP2 y b vdd vdd pch w=1u l=0.1u
MN1 y a n1 vss nch w=1.2u l=0.1u
MN2 n1 b vss vss nch w=1u l=0.1u
.ends
.subckt inv a y vdd vss
MN y a vss vss nch w=0.5u l=0.1u
MP y a vdd vdd pch w=1u l=0.1u
.ends
.subckt buf a y vdd vss
XI1 a n vdd vss inv
XI2 n y vdd vss inv
.ends
.subckt tie hi lo vdd vss
MP hi lo vdd vdd pch w=1u l=0.1u
MN lo hi vss vss nch w=1u l=0.1u
.ends
