* two inverters on a global rail with an unusual name, bulk tied to source
.global vana gana
.subckt top a c z
mp1 y a vana vana pch w=1u l=0.1u
mn1 y a gana gana nch w=1u l=0.1u
mp2 z y vana vana pch w=1u l=0.1u
mn2 z y gana gana nch w=1u l=0.1u
.ends
