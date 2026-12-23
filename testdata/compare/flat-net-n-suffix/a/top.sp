* flattened netlist whose cells have nets n1 and n2
.subckt top a b c vss
m1 a x1.n1 vss vss nch w=1u l=40n
m2 x1.n1 b x1.n2 vss nch w=2u l=40n
m3 x1.n2 c vss vss nch w=3u l=40n
c1 x1.n1 x1.n2 10f
.ends
