* power-good output called vdd_ok, driven by an inverter, no gate on it
.subckt top a vdd_ok vdd vss
mp y a vdd vdd pch w=1u l=0.1u
mn y a vss vss nch w=1u l=0.1u
mp2 vdd_ok y vdd vdd pch w=1u l=0.1u
mn2 vdd_ok y vss vss nch w=1u l=0.1u
.ends
