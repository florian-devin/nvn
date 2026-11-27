`include "file" section=name` reads only that section of a Spectre
`library`; a missing section raises `INC-E-NO-SECTION`; `ahdl_include` is
recorded, not parsed (`INC-I-AHDL`). Covers REQ-INC-002.
