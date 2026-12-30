* three equal slices and one of another size
.model nch nmos level=1
.subckt top in en out vss
M1 out in s1 vss nch w=1u l=40n
M2 s1 en vss vss nch w=2u l=40n
M3 out in s2 vss nch w=1u l=40n
M4 s2 en vss vss nch w=2u l=40n
M5 out in s3 vss nch w=1u l=40n
M6 s3 en vss vss nch w=2u l=40n
M7 out in s4 vss nch w=5u l=40n
M8 s4 en vss vss nch w=2u l=40n
.ends top
