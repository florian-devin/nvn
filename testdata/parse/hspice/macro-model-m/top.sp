* macro
.subckt nch_mac d g s b w=1u l=1u
M0 d g s b nch_core w=w l=l
.ends
M1 d g s b nch_mac w=2u l=1u
