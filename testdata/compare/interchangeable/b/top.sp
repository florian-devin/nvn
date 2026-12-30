* the same, renamed and shuffled, one of the equal slices resized
.model nch nmos level=1
.subckt top in en out vss
MA n9 en vss vss nch w=2u l=40n
MB out in n7 vss nch w=5u l=40n
MC out in n9 vss nch w=1.2u l=40n
MD n8 en vss vss nch w=2u l=40n
ME out in n8 vss nch w=1u l=40n
MF n6 en vss vss nch w=2u l=40n
MG n7 en vss vss nch w=2u l=40n
MH out in n6 vss nch w=1u l=40n
.ends top
