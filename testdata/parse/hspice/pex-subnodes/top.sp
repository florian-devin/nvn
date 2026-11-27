* Calibre xACT extraction, HSPICE format
.subckt inv in out vdd vss
MM1 out:2 in:1 vdd vdd pch w=1u l=0.1u
MM2 out:1 in:2 vss vss nch w=0.5u l=0.1u
R1 in in:1 12.5
R2 in:1 in:2 3.1
R3 out out:1 4.2
R4 out:1 out:2 4.0
R5 out:2 mm3:d 1.0
C1 in:1 vss 0.11f
C2 out:1 in:2 0.07f
C3 out vss 0.5f
R9 in out 50
Cload out vss cmim 1p
.ends
