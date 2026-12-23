# Dialect: Eldo (`eldo`)

> Status: Draft
> Related: [generic SPICE](spice-generic.md), [includes](../../input/includes-and-libraries.md)

Differences from [generic SPICE](spice-generic.md).

## Lexical

- Inline comment: `!` when at the start of a line or preceded by white space.
  Names ending in `!` (`vdd!`) are therefore not affected, and `!=` is the
  not-equal operator, never a comment (`.if (mode != 1)`).
- Expressions in `'…'` (braces tolerated).

## Statements

| Statement | Handling |
| --- | --- |
| `.subckt name ports… PARAM: p=v…` | `PARAM:` (and `PARAMS:`) introduce default parameters. |
| `X… nodes… name PARAM: p=v…` | Instance parameters after `PARAM:`; plain `p=v` also accepted. |
| `.connect n1 n2` | Net short: `n1` and `n2` become aliases of one net. |
| `.lib "file" [section]` | Include section, or the whole file when no section is given. `KEY=` forms are accepted and the key ignored. A bare name whose `.endl` follows (`.lib tt` … `.endl`) defines a section, as in the other dialects. |
| `.include "file"` | Include. |
| `.addlib [n] dir` | `PAR-W-UNSUPPORTED` in v1 (automatic subckt lookup by directory). |
| `.global` | Global nets. |
| `.option scale=s` | Geometry scaling. Every option, flags included (`.option aex`), is kept as a [setting](../../comparison/options-and-parameters.md#reading). |
| `Y` elements (special/FAS models) | Kind `other`, nodes after `PIN:` when present. |
| Eldo-only analysis and extraction commands (`.extract`, `.defmac`, `.setbus`, `.sigbus`, `.chrent`, `.plot`, `.probe`) | Ignored. |

## Example

```eldo
* bitline precharge
.include "cells/prech.inc"
.subckt prech bl blb pre vdd PARAM: wp=0.5u
MP1 bl  pre vdd vdd pch_svt w=wp l=40n   ! precharge BL
MP2 blb pre vdd vdd pch_svt w=wp l=40n   ! precharge BLB
MP3 bl  pre blb vdd pch_svt w=wp l=40n   ! equaliser
.ends prech
.connect vss 0
```

## Fixtures

`testdata/parse/eldo/`: `bang-comments-vs-names`, `param-keyword`, `connect`,
`lib-without-section`, `y-elements`, `option-flags`.
