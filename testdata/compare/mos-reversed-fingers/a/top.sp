* schematic
.model nch nmos level=54
.subckt top d g s e f vss
M1 d g s vss nch w=3u l=0.1u nf=3 ad=3p as=6p pd=3u ps=6u
M2 e g s vss nch w=1u l=0.1u ad=1p as=2p pd=1u ps=2u nrd=0.1 nrs=0.2
M3 f g s vss nch w=1u l=0.1u ad=1p as=2p pd=1u ps=2u
.ends
