* NAND2 with source-tied bulk on the upper NMOS (deep nwell)
.subckt top a b z vdd vss
mp1 y a vdd vdd pch w=1u l=0.1u
mp2 y b vdd vdd pch w=1u l=0.1u
mn1 y a x x nch w=1u l=0.1u
mn2 x b vss vss nch w=1u l=0.1u
mp3 z y vdd vdd pch w=1u l=0.1u
mn3 z y vss vss nch w=1u l=0.1u
.ends
