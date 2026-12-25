* the same device with drain and source exchanged
.model pch pmos level=1
.subckt top g vss
M1 x1 g x5 vss pch w=1.8u l=180n as=6f ad=33f ps=590n pd=450n
.ends top
