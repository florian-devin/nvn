* the same loops in another order
.model nch nmos level=1
.subckt top vss
MA x1 x2 vss vss nch w=4u l=40n
MB x2 x1 vss vss nch w=4u l=40n
MC x3 x3 vss vss nch w=4u l=40n
.ends top
