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
| `parameters a=1 b=a*2` | Parameters of the current scope (global or subckt defaults). |
| `name (nodes) master p=v…` | Element; parentheses optional (`name n1 n2 master …` is also valid). |
| `model name type p=v…` | Model; `type` gives the kind ([device classification](../device-classification.md#model-kinds)). |
| `include "file" [section=name]` | Include. |
| `ahdl_include "file"` | Recorded, not parsed. |
| `library name` / `section name` / `endsection` / `endlibrary` | Library sections. |
| `global nets…` | Global nets; `global 0` declares the ground. |
| `name options scale=s …` / `simulatorOptions options …` | Only `scale` is used. |
| `statistics { … }` | Skipped. |
| `real`/function definitions | Supported in expressions when simple; otherwise `PAR-W-UNSUPPORTED`. |
| Analyses (`tran`, `ac`, `dc`, `noise`, `info`, `save`, `ic`, `nodeset`, …) | Ignored. |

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

## Fixtures

`testdata/parse/spectre/`: `lang-switch`, `include-section`, `inline-subckt`,
`escaped-names`, `case-sensitive-nets`, `primitives`, `model-type-param`,
`mega-vs-milli`, `continuation-backslash`.
