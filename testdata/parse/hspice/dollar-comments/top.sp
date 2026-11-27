* sense amplifier
.param wsa=0.8u
.subckt sa t b en vdd vss
MN1 t b tail vss nch_svt w='wsa' l=40n nf=2  $ cross-coupled
MN2 b t tail vss nch_svt w='wsa' l=40n nf=2
MN3 tail en vss vss nch_svt w=1.6u l=40n m=2
R1 t b;x 1x
.ends sa
