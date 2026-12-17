# Dialect: SPEF (`spef`)

> Status: Draft
> Related: [DSPF](dspf.md), [reduction](../../comparison/reduction.md#1-parasitic-folding),
> [capacitance](../../comparison/capacitance.md), [resistance](../../comparison/resistance.md),
> [chunked parsing](../chunked-parsing.md)

SPEF (Standard Parasitic Exchange Format, IEEE 1481) describes the
parasitic RC(L) network of every net of one design cell. Unlike DSPF it is
not SPICE syntax and holds no device statements: devices are only named by
the instance pins that the nets connect. nvn reads SPEF with its own
parser and maps it to the same netlist model as a DSPF file, so that
folding, the capacitance analysis and the resistance analysis work
unchanged. SPEF files are often gzipped (`.spef.gz`, REQ-IN-003).

```spef
*SPEF "IEEE 1481-1998"
*DESIGN "inv_chain"
*DIVIDER /
*DELIMITER :
*BUS_DELIMITER [ ]
*T_UNIT 1 NS
*C_UNIT 1 FF
*R_UNIT 1 OHM
*L_UNIT 1 HENRY

*NAME_MAP
*1 n1
*2 MX1/M1

*PORTS
in I
out O

*D_NET *1 0.35
*CONN
*I *2:D O *D pch
*I MX2/M1:G I
*CAP
1 *1:1 0.30
2 *1:1 n2:1 0.05
*RES
1 *2:D *1:1 2.0
2 *1:1 MX2/M1:G 1.0
*END
```

## Lexical rules

- Tokens are separated by blanks; a line is a statement. There are no
  continuation lines, so a chunk may start at any line start
  ([chunked parsing](#parallel-parsing)).
- `//` starts a comment to the end of the line; `/* … */` is a comment,
  also over several lines.
- `\` escapes the next character in a name (`a\[3\]`, `x\/y`); nvn removes
  the backslash, so that names compare with those of other formats.
- Keywords start with `*` and are matched without case.

## Header

| Keyword | Meaning |
| --- | --- |
| `*SPEF` | Format marker (decisive for detection). |
| `*DESIGN "name"` | Design name: the name of the cell the file describes. |
| `*DATE`, `*VENDOR`, `*PROGRAM`, `*VERSION`, `*DESIGN_FLOW` | Metadata, kept in the header. |
| `*DIVIDER c` | Hierarchy divider in names (often `/`). |
| `*DELIMITER c` | Separator between instance and pin, and between net and node index (often `:`). |
| `*BUS_DELIMITER a [b]` | Bus bit brackets. |
| `*T_UNIT`, `*C_UNIT`, `*R_UNIT`, `*L_UNIT` | Units: a number and `NS`/`PS`, `PF`/`FF`, `OHM`/`KOHM`, `HENRY`/`MH`/`UH`. |

- **REQ-DIA-010** Header records MUST be read from the head of the file
  (its first 64 KiB, decompressed) before any chunk is parsed, since every
  chunk needs the delimiter and the units. Values of `*CAP`, `*RES` and
  `*INDUC` entries, the total capacitance of `*D_NET` and the `*L` loads
  are multiplied by their unit (default `1 PF`, `1 OHM`, `1 HENRY`).
- A value is a number or a triplet `min:typ:max`; nvn uses the typical
  (middle) value. Another number of values uses the first one.

## Name map

`*NAME_MAP` is followed by entries `*<index> name`. Any name written
`*<index>` elsewhere (a net, an instance, a port, the net or instance
part of `*<index><delimiter>suffix`) stands for the mapped name.

- **REQ-DIA-011** Every `*<index>` reference MUST be replaced by its mapped
  name before the names are used, so that a SPEF file with a name map and
  one without give the same netlist. A reference to an index the map does
  not define raises `SPEF-W-UNDEFINED-NAME` and is kept as written.

## Design cell and ports

- **REQ-DIA-012** A SPEF file MUST be read as the subcircuit named by
  `*DESIGN` (the file stem when the header has none), whose ports are the
  entries of `*PORTS` and `*PHYSICAL_PORTS`, in file order, with their
  direction (`I`, `O`, `B`). Port attributes (`*C`, `*L`, `*S`, `*D`) are
  ignored.
- `*POWER_NETS` and `*GROUND_NETS` are kept in the header (space
  separated); they do not change folding.

## Net sections

```
*D_NET net total_cap
*CONN
*P port dir [attributes]
*I inst<delimiter>pin dir [attributes] [*D cell]
*N net<delimiter>index *C x y
*CAP
id node value                 (to ground)
id node1 node2 value          (coupling)
*RES
id node1 node2 value
*INDUC
id node1 node2 value
*END
```

- **REQ-DIA-013** A `*D_NET` (or `*D_PNET`) section MUST be read like a DSPF
  net section ([REQ-DIA-001](dspf.md#net-sections)): `*P` and `*I`
  nodes belong to the section's net, nodes named `net<delimiter>index`
  belong to their net by name, and the `*CAP`, `*RES` and `*INDUC` entries
  are parasitic elements reduced while parsing
  ([streaming reduction](../../comparison/reduction.md#streaming-reduction)).
  A capacitor with one node is a capacitor to ground (net `0`, a ground
  alias). `*N` records only give coordinates and are ignored.
- Parasitic elements are named after their entry and net: `C3@BL` is entry
  3 of the `*CAP` section of net `BL` (the same for `R` and `L`). These are
  the names shown as contributors and, with
  `parasitic_resistors = keep`, the names of the kept elements.
- **REQ-DIA-014** A coupling capacitor is usually listed in the `*CAP`
  sections of both its nets. nvn MUST count it once: the coupling
  capacitors between the same two candidate nets (the nets the two nodes
  are named after, before folding: `a:1 b:2` is between `a` and `b`; an
  instance pin is its own candidate) are summed per section that lists
  them, and only the sum of the section whose net name sorts first (by
  key) is used. When another section's sum differs from it by more than
  0.1 %, `SPEF-W-COUPLING-MISMATCH` is raised. The parasitic summary
  counts the capacitors left out as `mirrored` (also those below
  `min_cap`: only the used listing counts toward `below_min_cap`). *show all* lists the same
  capacitors.
- Reduced nets (`*R_NET`, `*R_PNET`) raise `PAR-W-UNSUPPORTED` once per
  file and are skipped up to their `*END`; so are hierarchical SPEF
  definitions (`*DEFINE`, `*PDEFINE`), with the same diagnostic.

## Instances

SPEF has no device statements. So that a SPEF side has devices to match,
nvn builds one instance per instance named in `*I` records.

- **REQ-DIA-015** Every instance named in an `*I` record MUST become a
  black-box element of the design cell, named as written (the divider is
  mapped to `.` for anchoring, as in [DSPF](dspf.md#instance-section)).
  Its master is the `*D` cell of the first of its pins that has one, or
  `spef_cell`. For every master, nvn defines an empty cell inside the
  design cell whose ports are the pins of all its instances, in natural
  order; each instance connects every port to its pin node
  (`inst<delimiter>pin`, which folding resolves to the net), and a pin the
  file never names to a node of its own. Instances are listed in the
  order of their first `*I` record.
- Device type rules apply to the master names (REQ-PAR-036): an `*I`
  record with `*D nch` gives a MOS device when a rule recognises `nch`.
- Combining a SPEF file with the netlist that holds the devices of the same
  cell (back-annotation) is not supported in v1: read on one side, the two
  definitions of the cell are duplicates (`PAR-W-DUP-SUBCKT`).

## Parallel parsing

- **REQ-DIA-016** A SPEF file MUST be parsed in parallel chunks with the
  same result for any chunk size and number of workers
  ([REQ-PAR-052](../chunked-parsing.md)):
  1. chunks start at any line start;
  2. when the head has a `*NAME_MAP`, a first pass reads the chunks that
     hold the name map, a batch of chunks per round on all workers, and
     stops at the first chunk where the map ends; the map is merged in
     chunk order (a later entry for an index wins). A chunk that closes
     a `/* */` comment is scanned for a start outside and inside the
     comment, and the scan that matches the state at its start, known in
     chunk order, is used;
  3. the second pass parses every chunk. A chunk does not know the
     section in effect at its start (`*CAP` or `*RES`, and the net): it
     parses from its first *anchor* (`*D_NET`, `*R_NET`, `*END`, or a
     header or top-level keyword) and keeps the lines before it, up to
     1 MiB. A chunk that closes a `/* … */` comment is also parsed for a
     start inside the comment (its anchor line keeps the comment state at
     its start: `*/ *D_NET n 1` starts net `n`). Once every chunk is
     parsed, the sections in effect are known in chunk order, the parse
     that matches the comment state is used and the kept lines are parsed
     with the known section; a chunk with more lines before its first
     anchor is read and parsed again, unless they are name map entries or
     lines of a skipped section, which give nothing.
- Total capacitance and every reduction aggregate are exact
  ([REQ-CMP-062](../../comparison/capacitance.md#exact-sums)), so the
  merge order does not change sums.

## IR

SPEF files use the DSPF part of the model (`DSPFInfo`,
[DSPF IR](dspf.md#ir-extension)): the header holds the SPEF keywords
(`SPEF`, `DESIGN`, `BUS_DELIMITER`, `C_UNIT`, …), `*D_NET` sections are
`Nets`, `*P` and `*I` records are their `Nodes`. The `*D` cell of an
`*I` record only chooses the master of its black-box instance (see above):
it is not kept on the node, so that `DSPFNode` stays as small as for DSPF,
whose files can hold billions of instance pins (REQ-GEN-022). `*N` records
are not counted as sub-nodes.

## Fixtures

`testdata/parse/spef/`: `header-units`, `name-map`, `coupling-mirror`,
`instances`, `reduced-net`, `comments-escapes`, `keep-resistors`,
`comment-boundary`, `name-map-comments`;
`testdata/rosetta/inv-chain/extracted.spef` (the parasitics of
`extracted.dspf`).
