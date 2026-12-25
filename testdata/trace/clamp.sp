* separate bulk nets; grounded-gate clamp and an always-on PMOS on vdd
.subckt top a y k vdd vss nw pw
mc vdd vss vss pw nch w=9u l=0.1u
mt k vss vdd nw pch w=1u l=1u
mp y a vdd nw pch w=1u l=0.1u
mn y a vss pw nch w=1u l=0.1u
.ends
