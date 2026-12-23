* Calibre xRC extraction, with a shield line
.subckt top a b vss
m1 a b vss vss nch w=1u l=1u
c1 a vss 1f
c2 a shield 40f
c3 b shield 40f
.ends
