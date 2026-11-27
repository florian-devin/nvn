Extraction output in HSPICE format: the banner and the sub-node names
(`out:2`) make R and C parasitic (REQ-PAR-035); sub-nodes fold into their
base net by naming, `mm3:d` through the network; designed MOS pins on
sub-nodes land on their nets (written nodes kept); `R9` joins two named
nets and is kept with `CMP-W-FOLD-MERGES-NETS` (REQ-CMP-031); `Cload` has
a model and stays designed.
