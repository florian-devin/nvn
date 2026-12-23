# Dialect: CDL (`cdl`, also most `.spi` files)

> Status: Draft
> Related: [generic SPICE](spice-generic.md), [format detection](../../input/format-detection.md)

CDL (Circuit Description Language) is the SPICE subset used by LVS tools and
written by schematic netlisters for LVS. `.spi` is a file extension commonly
used for CDL and for HSPICE-style extraction outputs; detection decides which
([format detection](../../input/format-detection.md)).

Differences from [generic SPICE](spice-generic.md).

## Lexical

- No title line.
- `*.` lines are **directives**, not comments (table below).
- `$` extensions on element lines are parsed before the inline-comment rule:
  `$[name]`, `$.MODEL=name`, `$SUB=net`, `$W=…`, `$L=…`, `$X=…`, `$Y=…`,
  `$D=…`, `$T=…`, with or without white space around `=`. `$[name]` may
  follow a named value (`r=1k $[rppoly]`). Any other `$` (white-space preceded) starts a comment.

## Directives

| Directive | Handling |
| --- | --- |
| `*.PININFO pin:dir …` | Port directions (`I`, `O`, `B`, `P`) for the current `.SUBCKT`. |
| `*.GLOBAL nets…` / `.GLOBAL` | Global nets. |
| `*.CONNECT n1 n2` | Net short (alias). |
| `*.SCALE METER` / `*.SCALE MICRON` | Units of unsuffixed geometric values ([values](../values-units-expressions.md#geometry-scaling)). |
| `*.EQUATION`, `*.BIPOLAR`, `*.RESI`, `*.CAPA`, `*.DIOAREA`, `*.DIOPERI`, `*.CAPAREA`, `*.LDD` | Recorded in the IR options; `PAR-W-UNSUPPORTED` when they would change values. |

## Elements

| Form | Meaning |
| --- | --- |
| `XI0 a b c / inv` | Instance of `inv`; ` / ` separates nodes from the cell. |
| `XI0 a b c inv` | Same, without separator. |
| `R0 a b 1k $[rppoly] $W=0.4u $L=2u` | Resistor with model `rppoly` and geometry. |
| `C0 a b 10f $[cmom]` | Capacitor with model. |
| `D0 a k ndio 1p 4u` / `D0 a k $[ndio]` | Diode; the numbers are the area and the perimeter. |
| `MM0 d g s b nch W=1u L=100n M=1` | MOSFET. |
| `$SUB=vss` | Substrate connection, stored as an extra pin `sub` of R/C/L/D devices and [compared](../../comparison/matching.md#substrates). |

- Names ending in `!` are global nets when `cdl.bang_is_global` is true
  (default), as written by Virtuoso.

## Example

```cdl
.SUBCKT inv a y vdd! vss!
*.PININFO a:I y:O vdd!:B vss!:B
MM0 y a vss! vss! nch W=0.42u L=0.04u M=1
MM1 y a vdd! vdd! pch W=0.84u L=0.04u M=1
.ENDS
.SUBCKT buf a y vdd! vss!
XI0 a n1 vdd! vss! / inv
XI1 n1 y vdd! vss! / inv
R0 n1 n1x 120 $[rppoly] $W=0.4u $L=1u
.ENDS
```

## Fixtures

`testdata/parse/cdl/`: `pininfo`, `slash-instances`, `dollar-model`,
`scale-micron`, `bang-globals`, `connect`, `spi-extension-cdl`,
`spi-extension-hspice`.
