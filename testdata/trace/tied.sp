* bulks on VPB/VNB nets; NAND2 with its second input tied to vdd
.subckt top a c y w vdd vss nwell psub
mp1 y a vdd nwell pch w=1u l=0.1u
mp2 y vdd vdd nwell pch w=1u l=0.1u
mn1 y vdd x psub nch w=1u l=0.1u
mn2 x a vss psub nch w=1u l=0.1u
mp3 w c vdd nwell pch w=1u l=0.1u
mn3 w c vss psub nch w=1u l=0.1u
.ends
