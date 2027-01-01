# Intermediate representation (IR)

> Status: Draft
> Related: [lexical rules](lexical-rules.md), [values](values-units-expressions.md),
> [device classification](device-classification.md), [comparison pipeline](../comparison/pipeline.md)

Every dialect parser produces the same IR. Everything after parsing works on
the IR only and never looks at dialect syntax again.

## Two levels

1. **Parsed netlist** — a faithful, hierarchical description of what the
   files say: definitions, elements with raw and evaluated values, source
   locations. One per side.
2. **Elaborated design** — the parsed netlist resolved against a top cell:
   parameters evaluated, masters resolved, device kinds assigned, black boxes
   decided, optionally flattened. This is the input of the comparison stages.

## Parsed netlist

```go
type Netlist struct {
    Side     Side                  // A or B
    Files    []File                // index = FileID
    Top      *Scope                // implicit top level (statements outside any subckt)
    Subckts  map[Key]*Subckt       // Key = normalised name (see "Names")
    Models   map[Key]*Model
    Globals  []string              // .global / global / *.GLOBAL
    Shorts   [][2]string           // .connect / *.CONNECT pairs
    Options  map[string]Value      // effective options nvn applies: scale, scalm, define.*, cdl.*
    OptionDefs []OptionDef         // every option definition, in reading order
    Params   []ParamDef            // top-level .param / parameters, in reading order
    DSPF     *DSPFInfo             // nil unless a DSPF file was read
    Diags    []Diagnostic
}

type File struct {
    ID          FileID
    Path        string             // absolute path, or virtual path for uploads/paste
    Dialect     Dialect
    Confidence  Confidence         // forced | detected | assumed
    Size        int64
    ModTime     time.Time
    IncludedAt  *Loc               // nil for entry files
    Resolution  string             // which include rule found it
    Mode        ReadMode           // full | declarations | skipped
    Checkpoints []Checkpoint       // sparse (offset, line) every 64 KiB, see chunked parsing
}

type Loc struct { File FileID; Line, Col, EndLine int32 }

type Subckt struct {
    Name      string               // as written
    Ports     []string
    PortDirs  []PinDir             // from *.PININFO when present
    Params    []ParamDef           // defaults
    Body      BodyState            // full | declarations | undefined
    Elements  []Element
    Models    map[Key]*Model       // models local to this subckt
    Conds     []*CondBlock         // blocks whose branch depends on the instance:
                                   // conditions, element ranges, parasitics
    Loc       Loc
}

type Element struct {
    Name     string                // as written: "MN12", "XI3", "c_1184"
    Prefix   ElementPrefix         // SPICE letter, or a Spectre primitive
    Nodes    []string              // in written order
    Master   string                // model, subckt or primitive name; "" if none
    Value    *Value                // positional value (R/C/L/V/I), if any
    Params   []Param               // in written order
    Parasitic bool                 // see device classification
    Loc      Loc
}

type Param struct { Name string; Value Value; Loc Loc }
type ParamDef struct { Name string; Default Value; Loc Loc }

type Model struct {
    Name   string
    Type   string                  // raw type: nmos, pmos, r, c, d, npn, bsim4, …
    Kind   DeviceKind              // derived, see device classification
    Params []Param
    BinOf  string                  // "nch" for "nch.3"
    Loc    Loc
}
```

`Value` is defined in [values, units and expressions](values-units-expressions.md).
`DSPFInfo` is defined in the [DSPF dialect](dialects/dspf.md).

## Simulator options

```go
type OptionDef struct {
    Name      string               // as written: "reltol", "post", "temp"
    Value     Value                // raw text; Num when a literal; empty for a flag
    Flag      bool                 // written without a value (.option post)
    Dialect   Dialect              // dialect of the statement
    Statement string               // Spectre statement name ("opts" in "opts options …")
    Subckt    string               // enclosing subcircuit, "" at top level
    Origin    string               // "" (from a file) or "config" (--set netlist.scale)
    Loc       Loc
}
```

`ParamDef` of a top-level parameter also records `Library` (read from a
model library file) and its `Section`, and `Origin = "define"` for a
`-D` override.

`OptionDefs` keeps every option definition of the side, the ones nvn
applies included (REQ-PAR-060); `Params` keeps every top-level parameter
definition (REQ-PAR-061). The effective definition of a name is the last
one (REQ-PAR-062). `Options` stays the small map of what reading and
elaboration apply. JSON: `option_defs`, in reading order. Rules:
[options and parameters](../comparison/options-and-parameters.md#reading).

## Elaborated design

```go
type Design struct {
    Side   Side
    Top    CellRef                 // chosen top cell
    Cells  []Cell                  // reachable cells, with evaluated params per variant
    Flat   *FlatNetlist            // present when hierarchy mode = flatten
}

type FlatNetlist struct {
    Nets      []Net                // index = NetID (uint32)
    Devices   []Device             // designed devices (index = DeviceID)
    Parasitic ParasiticSummary     // aggregated parasitics, never individual elements
}

type ParasiticSummary struct {
    Folded    []NetFold            // per net: sub-nodes and parasitic R folded into it
    CapPairs  []CapAggregate       // per unordered net pair: exact sum, count, top contributors
    Unfolded  []Device             // parasitic R kept because they join distinct named nets
    Stats     ReductionStats       // counts per folding strategy, intra-net caps, dropped caps
}

type Net struct {
    Name     string                // hierarchical, display form ("XI3.n014")
    Port     bool                  // port of the top cell
    Global   bool
    Aliases  []string              // names merged by .connect, globals, folding
    Parent   NetID                 // for sub-nodes after folding; self otherwise
}

type Device struct {
    Path     string                // hierarchical name, e.g. "XI3.M0"
    Kind     DeviceKind            // nmos, pmos, res, cap, … blackbox
    Model    string                // model or black-box cell name ("" for plain R/C)
    Pins     []Pin                 // role + NetID, in canonical role order
    Params   map[string]Value      // normalised names, evaluated values
    Origin   []ElementRef          // source elements (several after merging)
}

type Pin struct { Role PinRole; Net NetID }
```

## Names

- Every name keeps its **original spelling** for display.
- Identity uses a **key**: in case-insensitive dialects (SPICE family) the key
  is the lower-cased name; in Spectre it is the name as written.
- Hierarchical names use `.` as the display separator. The DSPF divider (often
  `/`) is converted for matching but the original name is kept as an alias.
  See [normalisation](../comparison/normalization.md).

## Parasitic elements are not materialised

With `parasitic_resistors = "fold"` (the default), parasitic R/C/L elements
are reduced while parsing ([streaming reduction](../comparison/reduction.md#streaming-reduction)).
They never exist as `Element` objects: the IR only holds their aggregates and
references (file, byte offset, line) to the largest contributors. This keeps
memory independent of their number ([performance](../architecture/performance.md#memory-model)).
`nvn parse --json` therefore dumps aggregates, not individual parasitic
elements.

## Invariants

- **REQ-PAR-001** Every IR object created from source MUST carry a valid `Loc`;
  merged or derived objects carry the locations of all their origins
  (aggregates carry the locations of their kept contributors).
- **REQ-PAR-002** The parsed netlist MUST be serialisable to JSON
  (`nvn parse --json`) in a stable order, which is what parser golden tests
  compare.
- Parsers never drop information silently: an unsupported statement becomes a
  diagnostic with its location.

## Implementation notes (M2)

The Go types in `internal/ir` follow the sketch above, with these
additions:

- `Netlist.Top` is a `Subckt` with an empty name; `Netlist.Includes` lists
  every include statement in statement order with its status (`ok`,
  `not-found`, `no-section`, `cycle`, `depth`, `duplicate`, `not-a-file`,
  `skipped`, `undefined-env`, `ahdl`) and the file it resolved to: the edges
  of the include tree. `Netlist.Stats` counts statements and the ignored
  analysis statements per keyword. `Netlist.DiagOverflow` counts the
  diagnostics not stored (REQ-PAR-040).
- `Subckt.Subckts` holds nested definitions; `Element.Kind` is the kind as
  far as parsing can tell ([device classification](device-classification.md));
  `Element.Sub` is the CDL `$SUB=` pin; `File.Lines`, `File.Sections`
  (sections read) and `File.Gzip` describe the file.
- JSON: field names in snake_case, maps with sorted keys, a location as
  `"file:line:col"` (with `-endline` for a statement on several lines, `-`
  for none), a value as `{"raw", "num", "expr", "str"}` where `expr` is the
  normalised expression text. Modification times, detection scores and
  line checkpoints are not written, so that the output depends only on the
  files' content.

## Implementation notes (M3)

- `Subckt.Parasitics` holds the aggregates of the body's parasitic elements
  (counts, ends resolved per folding strategy, network nodes, and
  `cap_pairs`: nets, exact sum as `{"f", "units_1e-24"}`, count and top
  contributors), `Subckt.Inline` marks a Spectre `inline subckt`.
- `Element.Written` (`written_nodes`) holds the nodes as written when
  folding replaced them by their nets; resistors kept by REQ-CMP-031 are
  elements with `parasitic` set.
- `Netlist.DSPF` is the [DSPF IR extension](dialects/dspf.md#ir-extension);
  `Netlist.Folders` the [folder discovery](../input/sources.md#folders)
  result (each file with its role: `entry`, `included`, `ignored` and a
  reason).
- Definitions and models written in Spectre are keyed by their name as
  written; SPICE family ones by their lower-case name.

## Implementation notes (1.6 step 2)

- `Netlist.OptionDefs` (`option_defs`) and `Netlist.Defines` (`defines`,
  the `-D` overrides with `origin = "define"`) are filled by the
  assembler; a `--set netlist.scale` is the first option definition,
  with `origin = "config"` and no location, so a file's `scale` still
  wins as before. `ParamDef.Library` and `Section` mark parameters read
  from model library files. `Netlist.OptionSettings` and
  `ParamSettings` give the effective and overridden definitions by
  lower-case name (one setting per definition for a
  [cumulative option](../comparison/options-and-parameters.md#cumulative-options)); `PAR-I-OVERRIDDEN` is raised once the side is read.
- A flag is written without `value` in `option_defs`.
- Only the last definition of a global parameter takes the evaluated
  value of an expression; an overridden one keeps its own expression.
- In a Spectre file, the options of a `simulator lang=spice` part have
  dialect `spice`. Spectre options other than `scale` are kept, never
  applied (`search`, `scalm`).

## Implementation notes (M4)

The elaborated design is `elab.Design`: `Nets` (display name, identity
key, `Port`, `Global`, `Ground`, `Aliases`, `Internal` for nets local to
an instance, `Placeholder` for the implicit bulk of a 3-terminal MOS),
`Devices` (path, kind, model, pins in canonical role order, evaluated
parameters, origins, and after normalisation `NormPath` and `ModelKey`),
`Caps` (capacitance per flat net pair, from the parasitic aggregates) and
`Instances` (every expanded instance path with its cell). In per-subcircuit
mode each cell is elaborated on its own (`elab.Options.Cell`, child
instances kept as black boxes with `Leaves`), and `elab.Cells` lists the
cells reachable from the top cell with their instance counts
([hierarchy](../comparison/hierarchy.md#implementation-notes-m6)).
