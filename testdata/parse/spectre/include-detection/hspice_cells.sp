* HSPICE cells
.option post probe
.subckt cellh a b
R1 a b 'rv*2'
.ends
.param rv=1k
