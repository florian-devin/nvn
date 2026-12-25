* a loop of one device and a loop of two
.model nch nmos level=1
.subckt top vss
M1 n6 n6 vss vss nch w=4u l=40n
M3 n10 n7 vss vss nch w=4u l=40n
M4 n7 n10 vss vss nch w=4u l=40n
.ends top
