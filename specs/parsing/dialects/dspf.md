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
  section, are **parasitic** and belong to that net's section.
- **REQ-DIA-001** Every node named in `*|P`, `*|I` and `*|S` records MUST be
  recorded as belonging to the section's net. Folding uses this membership
  directly, so DSPF sub-nodes never depend on name patterns.
- A capacitor whose nodes belong to two different nets is a **coupling**
  capacitor between those nets; one whose other node is the ground net (or
  `0`) is a ground capacitor.
- Element nodes not declared in the section raise `DSPF-W-UNKNOWN-NODE` and
  fall back to the sub-node name pattern.

## Instance section

After the net sections (often introduced by a comment such as
`* Instance Section`), element lines describe devices and instances. Their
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
    Header    map[string]string        // DESIGN, VENDOR, DIVIDER, …
    Divider   byte
    Delimiter byte
    GroundNet string
    Nets      []DSPFNet
}

type DSPFNet struct {
    Name      string
    TotalCap  Value
    Nodes     []string                 // ports, instance pins, sub-nodes
    Elements  []ElementRef             // parasitic elements of the section
    Loc       Loc
}
```

## Not supported in v1

- Reduced SPF (RSPF, pi-models per driver) — detected and reported as
  `PAR-W-UNSUPPORTED`.
- SPEF.

## Fixtures

`testdata/parse/dspf/`: `header`, `net-sections`, `coupling-caps`,
`instance-section`, `custom-divider-delimiter`, `unknown-node`,
`ground-net-alias`.
