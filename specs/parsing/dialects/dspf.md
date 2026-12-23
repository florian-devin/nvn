# Dialect: DSPF (`dspf`)

> Status: Draft
> Related: [generic SPICE](spice-generic.md), [reduction](../../comparison/reduction.md#1-parasitic-folding),
> [capacitance](../../comparison/capacitance.md)

DSPF (Detailed Standard Parasitic Format) is SPICE syntax plus structured
comment records starting with `*|`. It describes, for every net, its pins, the
instance pins it connects, its sub-nodes and the parasitic R/C network between
them, followed by an instance section with the devices.

## Header records

| Record | Meaning |
| --- | --- |
| `*\|DSPF version` | Format marker (decisive for detection). |
| `*\|DESIGN "name"` | Design name; preferred top cell. |
| `*\|DATE`, `*\|VENDOR`, `*\|PROGRAM`, `*\|VERSION` | Metadata, shown in the side summary. |
| `*\|DIVIDER c` | Hierarchy divider in names (often `/`). |
| `*\|DELIMITER c` | Separator between instance and pin, and between net and sub-node index (often `:`). |
| `*\|BUSBIT ab` | Bus bit brackets (e.g. `[]`). |
| `*\|GROUND_NET name` | The ground net for capacitors. |

## Net sections

```dspf
*|NET BL 21.06PF
*|P (BL B 0 12.5 3.2)
*|I (XI0/MN12:D XI0/MN12 D B 0 10.1 3.0)
*|S (BL:1 11.0 3.1)
*|S (BL:2 10.4 3.0)
R1 BL BL:1 0.82
R2 BL:1 BL:2 0.57
R3 BL:2 XI0/MN12:D 0.31
C1 BL:1 VSS 0.21f
C2 BL:2 BLB:3 0.11f
```

| Record | Fields | Meaning |
| --- | --- | --- |
| `*\|NET name cap` | net name, total capacitance | Starts the section of a net. |
| `*\|P (name type cap [x y])` | port node | A port of the design on this net. |
| `*\|I (node inst pin type cap [x y])` | instance-pin node | A device/instance pin on this net. |
| `*\|S (node [x y])` | sub-node | An internal node of this net. |

- Elements after a `*|NET` header, up to the next header or the instance
  section, are **parasitic** and belong to that net's section. A section
  also ends at `.subckt` and `.ends`.
- **REQ-DIA-001** Every node named in `*|P`, `*|I` and `*|S` records MUST be
  recorded as belonging to the section's net. Folding uses this membership
  directly, so DSPF sub-nodes never depend on name patterns.
- A capacitor whose nodes belong to two different nets is a **coupling**
  capacitor between those nets; one whose other node is the ground net (or
  `0`) is a ground capacitor.
- A node named `net<delimiter>index` belongs to that net, with or without
  an `*|S` record: folding does not need the record, and remembering every
  sub-node name would make memory grow with the parasitic density. Only
  sub-nodes whose name does not have this form (`*|S (n77)`) are
  remembered. A sub-node named after another net than its section's is
  resolved by its name.
- Parasitic element nodes that no section declares and that are not a net
  of a designed element raise `DSPF-W-UNKNOWN-NODE` once per node (at its
  first use) and are folded by name or through the resistor network. The
  rule does not depend on which section the element is in, which a chunk
  does not always know.

## Instance section

After the net sections, element lines describe devices and instances. The
instance section starts at a comment line `* Instance Section` (any case)
or at the first `M`, `X`, `D`, `Q` or `J` element after a net section, or at
an `R`, `C` or `L` element on its own instance pins (`C1 C1:PLUS C1:MINUS`).
`R`, `C` and `L` elements after that are designed, whatever their names and
nodes ([REQ-PAR-035](../device-classification.md#parasitic-elements)). Their
nodes are the instance-pin nodes declared in `*|I` records
(`XI0/MN12:D`), so after folding each device pin lands on its net.

- **REQ-DIA-002** Instance names keep the DSPF divider (`XI0/MN12`); for
  name-based anchoring the divider is mapped to `.` (see
  [normalisation](../../comparison/normalization.md)).
- `*|I` records whose instance is absent from the instance section raise
  `DSPF-W-MISSING-INSTANCE`.

## IR extension

```go
type DSPFInfo struct {
    Header    map[string]string        // DESIGN, VENDOR, DIVIDER, … (first DSPF file)
    Divider   string
    Delimiter string
    BusBit    string
    GroundNet string
    Nets      []DSPFNet
}

type DSPFNet struct {
    Name      string
    TotalCap  Value
    Nodes     []DSPFNode               // ports (*|P) and instance pins (*|I)
    SubNodes  int                      // number of *|S records
    Loc       Loc
}

type DSPFNode struct { Node, Kind, Inst, Pin string; Loc Loc }   // Kind "P" or "I"
```

The parasitic elements of a section are reduced while parsing
([streaming reduction](../../comparison/reduction.md#streaming-reduction)):
their aggregates are in the `Parasitics` of the subcircuit they are in.
Sub-node names and section byte ranges are not kept; *show all* (M6)
re-reads a section from its line through the line checkpoints.

## Not supported in v1

- Reduced SPF (RSPF, pi-models per driver) — detected and reported as
  `PAR-W-UNSUPPORTED`.

SPEF has its own parser: [SPEF](spef.md).

## Fixtures

`testdata/parse/dspf/`: `header`, `net-sections`, `coupling-caps`,
`instance-section`, `custom-divider-delimiter`, `unknown-node`,
`ground-net-alias`; `testdata/rosetta/inv-chain/extracted.dspf`.
