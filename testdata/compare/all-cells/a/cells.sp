* A cell library: unrelated flat cells, no top cell (REQ-CMP-022)
.subckt inv a y vdd vss
MP y a vdd vdd pch w=1u l=0.1u
MN y a vss vss nch w=0.5u l=0.1u
.ends
.subckt nand2 a b y vdd vss
MP1 y a vdd vdd pch w=1u l=0.1u
MP2 y b vdd vdd pch w=1u l=0.1u
MN1 y a n1 vss nch w=1u l=0.1u
MN2 n1 b vss vss nch w=1u l=0.1u
.ends
.subckt buf a y vdd vss
XI1 a n vdd vss inv
XI2 n y vdd vss inv
.ends
.subckt old a y vdd vss
R1 a y 1k
.ends
