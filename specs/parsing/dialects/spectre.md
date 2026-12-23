# Dialect: Spectre (`spectre`)

> Status: Draft
> Related: [lexical rules](../lexical-rules.md#spectre), [device classification](../device-classification.md#spectre-masters),
> [includes](../../input/includes-and-libraries.md)

Spectre's native syntax is a separate language: case-sensitive, `//`
comments, `\` continuation, parenthesised node lists and no leading dots.

## Statements

| Statement | Handling |
| --- | --- |
| `simulator lang=spectre\|spice [insensitive=yes]` | Switch language for the following lines. |
| `subckt name (ports) …` / `subckt name ports …` | Definition; parentheses optional. `inline subckt` is a normal definition whose single inner device takes the instance name when flattening. |
| `ends [name]` | End of definition. |
| `parameters a=1 b=a*2` | Parameters of the current scope (global or subckt defaults); global ones are [settings](../../comparison/options-and-parameters.md#global-parameters). |
| `name (nodes) master p=v…` | Element; parentheses optional (`name n1 n2 master …` is also valid). |
| `model name type p=v…` | Model; `type` gives the kind ([device classification](../device-classification.md#model-kinds)). |
| `include "file" [section=name]` | Include. |
| `ahdl_include "file"` | Recorded, not parsed (resolved and hashed in a [library comparison](../../comparison/model-libraries.md#encrypted-blocks-and-verilog-a)). |
| `pragma protect begin_protected` … `pragma protect end_protected` | Encrypted block: skipped (`INC-W-ENCRYPTED`), hashed in a library comparison. |
| `library name` / `section name` / `endsection` / `endlibrary` | Library sections. |
| `global nets…` | Global nets; `global 0` declares the ground. |
| `name options p=v …` / `simulatorOptions options …` | Every option is kept as a [setting](../../comparison/options-and-parameters.md#reading) with the statement name (REQ-PAR-060); `scale` is also applied. |
| `statistics { … }` | Skipped. |
| `if (cond) … else …` | [Conditional statement](#conditional-statements). |
| `real f(real a, …) { return …; }` | User function ([expressions](../values-units-expressions.md#expressions), REQ-PAR-026); another body raises `PAR-W-UNSUPPORTED`. |
| Analyses (`tran`, `ac`, `dc`, `noise`, `info`, `save`, `ic`, `nodeset`, …) | Ignored. |

## Conditional statements

```spectre
if (area < 100e-12) {
    M1 (d g s b) nch w=1u
    M2 (d g s b) nch w=2u
} else if (area < 400e-12)
    M1 (d g s b) nch w=3u
else
    M1 (d g s b) nch w=4u
```

- A branch is one statement, on the same line or the next one, another
  `if`, or a `{ … }` block. The braces may be on lines of their own, and
  several statements separated by braces may share a line.
- An `else` belongs to the nearest `if` that has none yet.
- The branch is chosen by the rules of
  [conditional blocks](../lexical-rules.md#conditional-blocks) (REQ-PAR-027).
- `if` inside a skipped block (`statistics`) is skipped with it.

## Names

- Case-sensitive: `VSS` and `vss` are different nets on this side.
  Cross-side comparison rules are in [normalisation](../../comparison/normalization.md).
- Names may be escaped with `\` (e.g. `net\<0\>` for `net<0>`); the escape is
  removed for display and matching.
- Hierarchical names in extraction outputs often contain `.` or `/` inside a
  single name (`XI3.M0`): such a name is one flat name, not a path, unless the
  side is flattened from hierarchy.

## Primitive parameters

| Primitive | Value parameter |
| --- | --- |
| `resistor` | `r` |
| `capacitor` | `c` |
| `inductor` | `l` |
| `vsource` | `dc`, `type`, … (kept raw) |
| `isource` | `dc`, `type`, … (kept raw) |

## Example

```spectre
// sense amp, extracted
simulator lang=spectre
include "models.scs" section=tt
subckt sram_ctrl BL BLB WL VDD VSS
    XI3.M0 (BL WL net014 VSS) nch_svt w=450n l=40n nf=1
    c_1184 (BLB BL) capacitor c=0.913f
    R_par_2194 (BLB BLB_1) resistor r=0.8
ends sram_ctrl
```

## Implementation notes (M3)

- A `+` at the start of a line also continues the previous statement, as in
  PDK model files of the test corpus; `*` lines are comments.
- Analyses and control statements written `name keyword …` (`tran`, `ac`,
  `dc`, `noise`, `xf`, `sp`, `pss`, `sweep`, `montecarlo`, `info`, `set`,
  `alter`, …) and the statements `save`, `ic`, `nodeset`, `statistics`
  are counted, not parsed. A statement whose master is an
  analysis keyword is an analysis.
- `{ … }` blocks other than the branches of an `if` and function bodies
  are skipped as a whole: what precedes the first `{` of a
  statement is read (`statistics`, `sweep1 sweep …`), the block is not. A
  `}` without a `{` is `PAR-E-SYNTAX`.
- `if`, `else` and function bodies may span chunks: chunks give context-free
  marks, which one pass over the items of the file turns into the
  conditional items of the SPICE family and into functions
  ([chunked parsing](../chunked-parsing.md#implementation-notes-m3)).
- Masters: in addition to the primitives of
  [device classification](../device-classification.md#spectre-masters),
  `pvcvs`, `pvccs`, `pccvs`, `pcccs`, `transformer`, `dcfeed`, `dcblock`,
  `nport`, `tline`, `delay`, `relay`, `winding`, `core`, `zcvs`, `zccs` are
  primitives of kind `other`. A master matching `device_type_rules` (a PDK
  device without definition) takes that kind, as an `X` element does.
- `resistor`, `capacitor`, `inductor` (and instances of a model of that
  kind) take their value parameter (`r`, `c`, `l` or `value`) as the
  element value; the plain primitives have no master, like a SPICE `R`
  without model, so that both compare as the same IR. Parameters of
  sources and of `mutual_inductor` are kept as written.
- Names are case-sensitive: definitions written in Spectre are keyed by
  their name as written. A SPICE reference finds a Spectre definition
  through its lower-case key; a Spectre reference finds a SPICE definition
  by its lower-case key, never a Spectre definition of another case.
  Parameter names are still compared without case.
- `simulator lang=…` statements split a chunk into parts parsed by the
  parser of their language ([chunked parsing](../chunked-parsing.md#implementation-notes-m3)).

## Fixtures

`testdata/parse/spectre/`: `lang-switch`, `include-section`, `inline-subckt`,
`escaped-names`, `case-sensitive-nets`, `primitives`, `model-type-param`,
`mega-vs-milli`, `continuation-backslash`, `blocks`, `analyses-options`,
`include-detection`, `parasitic-extracted`, `options-override`, `if-else`,
`functions`.
