* extracted
.model nch nmos level=54
.subckt top d g s e f vss
M1 s g d vss nch w=1u l=0.1u ad=2p as=1p pd=2u ps=1u
M1@2 d g s vss nch w=1u l=0.1u ad=1p as=2p pd=1u ps=2u
M1@3 d g s vss nch w=1u l=0.1u ad=1p as=2p pd=1u ps=2u
M2 s g e vss nch w=1u l=0.1u ad=2p as=1p pd=2u ps=1u nrd=0.2 nrs=0.1
M3 s g f vss nch w=1u l=0.1u ad=1p as=2p pd=1u ps=2u
.ends
