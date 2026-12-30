# Diagnostics

> Status: Draft
> Related: [IR](intermediate-representation.md), [includes](../input/includes-and-libraries.md)

## Structure

```go
type Diagnostic struct {
    Code     string     // stable identifier, e.g. "INC-E-NOT-FOUND"
    Severity Severity   // error | warning | info
    Side     Side       // A, B, or both
    Message  string     // English, one sentence, no trailing period
    Loc      *Loc       // where it happened
    Related  []Loc      // other relevant locations (first definition, …)
    Data     map[string]string // machine-readable details (path, name, …)
}
```

- Codes have the form `<AREA>-<E|W|I>-<NAME>`. A code's severity letter never
  changes; a code is never reused for another meaning.
- **REQ-PAR-040** At most 1,000 diagnostics are stored per code and side; the
  rest are counted. Diagnostics never cause unbounded memory growth.
- `--strict` turns warnings into errors for exit-code purposes only.

## Presentation

- The side summary shows counts by severity; clicking opens the
  **diagnostics drawer**: grouped by code, with count, message, and a list of
  locations that open the source view.
- `nvn parse` and batch mode print them as `file:line:col: severity: message
  [CODE]`.

## Catalogue

New codes are added here in the pull request that introduces them.

| Code | Severity | Meaning |
| --- | --- | --- |
| `IN-E-NOT-FOUND` | error | Entry path does not exist or is not readable. |
| `IN-E-BINARY` | error | File looks binary; ignored. |
| `IN-W-MULTI-ROOT` | warning | Folder has several root files; all are used as entry files. |
| `IN-I-IGNORED` | info | Folder file ignored (not a netlist). |
| `LEX-I-TITLE` | info | First line treated as title. |
| `LEX-I-ALTER` | info | Reading stopped at `.alter`. |
| `LEX-W-CONDITION` | warning | The condition of an `.if` or of a Spectre `if` could not be evaluated; first branch used. Raised by parsing, and by elaboration for a condition on the parameters of a cell (once per condition). Also raised when another file defines, after a condition of a cell, a parameter of the cell whose global value decided it. |
| `LEX-E-LINE-TOO-LONG` | error | Statement longer than the limit; skipped. |
| `LEX-E-UNBALANCED` | error | Unbalanced quote, brace or parenthesis; statement skipped. |
| `LEX-W-CONTINUATION` | warning | Continuation line (`+`) with no statement before it; ignored. |
| `IN-W-UNSUPPORTED-DIALECT` | warning | File of a dialect not read by this version; skipped. Raised by M2 for Spectre and DSPF files; no longer raised since M3. |
| `INC-E-NOT-FOUND` | error | Include file not found. |
| `INC-E-NO-SECTION` | error | Library section not found. |
| `INC-E-CYCLE` | error | Include cycle; cyclic include skipped. |
| `INC-E-DEPTH` | error | Include depth limit reached. |
| `INC-E-UNDEFINED-ENV` | error | Environment variable in include path is not defined. |
| `INC-E-NOT-A-FILE` | error | Include target is not a regular file (or is a URL). |
| `INC-W-AMBIGUOUS` | warning | Relative include resolves to different files under different rules. |
| `INC-W-ENCRYPTED` | warning | Encrypted block skipped. |
| `INC-I-DUPLICATE` | info | File/section already included; not read again. |
| `INC-I-SKIPPED` | info | Model library skipped by configuration. |
| `INC-I-AHDL` | info | Verilog-A include recorded, not parsed. |
| `PAR-E-SYNTAX` | error | Statement could not be parsed; skipped. |
| `PAR-W-UNSUPPORTED` | warning | Statement recognised but not supported; ignored. |
| `PAR-W-DUP-SUBCKT` | warning | Subcircuit defined several times with different content. |
| `PAR-W-CONDITION` | warning | A model, function, subcircuit, global net, connection or `scale` option is defined in a conditional branch that depends on the parameters of the cell: every instance uses it, whatever its branch (REQ-PAR-027). |
| `PAR-W-UNDEFINED-SUBCKT` | warning | Instance of an undefined subcircuit; treated as a black box. |
| `PAR-W-UNKNOWN-MASTER` | warning | Spectre master is not a subckt, model or primitive. |
| `PAR-W-UNKNOWN-POLARITY` | warning | MOS model type unknown; kind `mos`. |
| `PAR-W-AMBIGUOUS-NAME` | warning | A name without definition looks like a transistor and has a logic-gate word; read as a transistor or a black box by the share of transistors among the active devices of the design, counted per instance ([ambiguous names](device-classification.md#ambiguous-names)). Once per name. |
| `PAR-W-AMBIGUOUS-VALUE` | warning | R/C/L token could be a model or a value. |
| `PAR-W-DUPLICATE-VALUE` | warning | Positional and named value both given. |
| `PAR-W-PORT-COUNT` | warning | Instance node count differs from the subcircuit port count. |
| `VAL-W-TRAILING-UNIT` | warning | Unexpected letters after a Spectre number. |
| `VAL-I-SCALM` | info | `scalm` option ignored. |
| `VAL-W-SUSPICIOUS-GEOMETRY` | warning | MOS geometry implausible after scaling; a `scale` option is probably missing. |
| `PAR-I-EMPTY-SUBCKT` | info | Empty subcircuit definition treated as a black box. |
| `PAR-I-OVERRIDDEN` | info | An option or global parameter is defined more than once with different values; the last definition is effective (REQ-PAR-062). Once per setting, related locations on the overridden definitions. |
| `EXPR-W-UNDEFINED` | warning | Expression uses an undefined name or function (raised by parsing, and per instance by elaboration): the value is kept as written and compared as text. A warning, not an error: netlists are often given without the parameter values of their test bench (`m=number`). Before 1.1 the code was `EXPR-E-UNDEFINED`, an error. With `--strict` it is an input error like any warning. A parasitic capacitor whose value cannot be evaluated is ignored with this warning. |
| `EXPR-E-DEFINE` | error | A `-D NAME=VALUE` value is not a number or an expression (before 1.1: `EXPR-E-UNDEFINED`). |
| `EXPR-E-CYCLE` | error | Parameters reference each other in a cycle. |
| `EXPR-E-LIMIT` | error | Expression exceeds a size or depth limit. |
| `ELAB-E-NO-TOP` | error | No top cell could be chosen. |
| `ELAB-W-MULTI-TOP` | warning | Several top-cell candidates; one was chosen to stand for the side where one cell is needed (side summary). A comparison compares every cell instead (REQ-CMP-022). |
| `ELAB-E-RECURSION` | error | Subcircuit instantiates itself (directly or indirectly). |
| `ELAB-W-CONDITION` | warning | A cell compared on its own (per-subcircuit mode, library comparison) has conditional branches that its default parameters do not select: they are not compared (REQ-PAR-027). Once per cell. |
| `ELAB-W-PIN-SWAP` | warning | A `pin_swap` item names a cell but finds fewer than two of its pins: it does nothing for that cell (REQ-PAR-037). Once per item and cell, on the side that declared the item. |
| `DSPF-W-UNKNOWN-NODE` | warning | Parasitic element node of a DSPF file not declared in a `*\|NET` section and not a net of a designed element (raised once per node, at its first use). |
| `DSPF-W-MISSING-INSTANCE` | warning | `*\|I` record refers to an instance absent from the instance section. |
| `SPEF-W-UNDEFINED-NAME` | warning | A SPEF `*<index>` reference that the name map does not define; kept as written. |
| `SPEF-W-COUPLING-MISMATCH` | warning | The coupling capacitors between two nets differ by more than 0.1 % between the `*CAP` sections that list them; the section of the net whose name sorts first is used. |
| `CMP-W-FOLD-MERGES-NETS` | warning | A parasitic resistor joins two distinct named nets; it is kept as a device. |
| `CMP-I-FOLD-NETWORK` | info | Parasitic nodes resolved by network folding (count and memory used). |
| `RES-W-NO-SLOTS` | warning | LSF job without slot information; 1 worker used. |
| `RES-I-MULTI-HOST` | info | LSF allocation spans several hosts; only the local slots are used. |
| `RES-W-OVERSUBSCRIBED` | warning | `--jobs` exceeds the allocated cores. |
| `RES-W-MEMORY` | warning | Estimated peak memory exceeds 90 % of the memory limit. |
| `IN-I-GZIP-SERIAL` | info | Gzip file decompressed in a single stream; parsing is parallel but throughput is limited by decompression. |
| `CMP-W-PARTIAL-MATCH` | warning | Matching ended with ambiguous classes resolved by heuristics. |
| `CMP-I-INTERCHANGEABLE` | info | Groups of devices or nets that nothing tells apart: the pairs made inside a group are arbitrary ([interchangeable groups](../comparison/matching.md#interchangeable-groups)). |
| `CMP-W-DEVICE-MAP` | warning | A `device_map` entry was skipped: a path names no device, the two devices have different kinds, or a device is already in an earlier entry ([manual device pairs](../comparison/matching.md#manual-device-pairs)). |
| `CMP-W-AMBIGUOUS-NAME` | warning | One side read an ambiguous name as a transistor and the other as a cell; both read it as the transistor ([ambiguous names](device-classification.md#ambiguous-names)). |
| `CMP-I-GROUND-ALIAS` | info | Nets merged as ground aliases. |
| `CMP-I-SUBSTRATE` | info | The substrate net of some devices (CDL `$SUB=`) is not compared: the other side gives none to the devices of their kind and model (REQ-CMP-049). |
| `CMP-I-ALL-CELLS` | info | A side has no top cell: every subcircuit is compared with the subcircuit of the same name (REQ-CMP-022). |
| `CMP-W-NAME-COLLISION` | warning | Two nets of one side have the same normalised name; they stay distinct and are not anchored by name (REQ-CMP-010). |
| `CMP-E-UNSUPPORTED` | error | Comparison option value not available in this version (none since M6). |
| `CMP-E-FLAT` | error | `hierarchy = per_subckt` with a flat side (its top cell instantiates no subcircuit): only *Flatten both* is available (REQ-CMP-021). A usage error in batch mode. |
| `LIB-I-MODE` | info | Comparison mode chosen automatically (`libraries` or `netlists`) and why (REQ-CMP-080). |
| `LIB-E-DUPLICATE-SECTION` | error | Library section defined twice on one side; the first definition is used and the run continues (exit code 3 only with `--strict`) (REQ-CMP-081). |
| `LIB-W-SECTION` | warning | The `sections` option (`--section`) names a section that A does not define, or `sections` / `section_map` are set in a netlist comparison, where they are ignored (REQ-CMP-081). |
| `LIB-W-SECTION-MAP` | warning | A `section_map` entry names a section that its side does not define (REQ-CMP-082). |
| `LIB-W-SCALM` | warning | `.option scalm` present; it is applied to the L and W bin range bounds only, other model parameters are compared as written (REQ-CMP-083). |
| `LIB-W-BIN-NO-RANGE` | warning | A bin does not write a range bound that other bins of its family write; the simulator default is used (0, or unbounded) and the bin is still paired by range (REQ-CMP-085). |
| `LIB-W-BIN-OVERLAP` | warning | Two bins of a family overlap on one side; bins with equal ranges are paired by bin number order and keyed by ordinal (REQ-CMP-085). |
| `LIB-W-AHDL-NOT-FOUND` | warning | In a library comparison, a Verilog-A file (`ahdl_include`, `.hdl`) is not found; its `ahdl` row compares it as missing (REQ-CMP-088). |
| `LIB-W-BIN-GAP` | warning | A family's bins leave a hole inside their bounding box on one side (REQ-CMP-085). |
| `FLT-E-QUERY` | error | A query does not parse or check: a scope filter (`exclude`, `--scope`; the comparison does not run) or the query of `nvn query`. |
| `IN-E-STRICT` | error | `--strict`: the inputs have errors or warnings (exit code 3); the message counts them. |
| `IN-E-RESULT` | error | `nvn query`: the file is not a result document written by `nvn compare --json`. |
| `TRC-E-NODE` | error | `nvn trace`: no net has the name given with `--node`, `--supply`, `--ground` or `--not-supply`; the closest names are listed (exit code 3). |
| `TRC-W-NO-SUPPLY` | warning | `nvn trace`: no net is recognised as a high or a low supply; name it with `--supply` or `--ground` (REQ-CLI-034). |
| `TRC-W-SUPPLY-NAME` | warning | `nvn trace`: a net has the name of a supply but is used as a signal (`vdd_ok`), and is read as one (REQ-CLI-034). |
| `TRC-W-SUPPLY-MISSED` | warning | `nvn trace`: a net that is read as a signal looks like a supply: the bulk of several transistors and no gate (REQ-CLI-034). |
| `CLI-E-USAGE` | error | Usage error (exit code 2): a wrong argument, combination of options or value. |
| `CLI-E-UNKNOWN-OPTION` | error | Unknown option; the closest option is suggested. |
| `CLI-E-MISSING-VALUE` | error | An option that takes a value is the last argument. |
| `CLI-E-VALUE` | error | Invalid option value (number, enumeration, duration, size). |
| `CLI-E-NONINTERACTIVE` | error | `nvn` without a command in a script, CI or an AI agent (`NVN_NONINTERACTIVE`, `CI`, `CLAUDECODE`): the interface is not started. |
