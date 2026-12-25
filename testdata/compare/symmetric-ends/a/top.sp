* drain and source on nets that only the areas tell apart
.model pch pmos level=1
.subckt top g vss
M1 n5 g n1 vss pch w=1.8u l=180n ad=6f as=33f pd=590n ps=450n
.ends top
