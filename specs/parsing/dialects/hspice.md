# Dialect: HSPICE (`hspice`)

> Status: Draft
> Related: [generic SPICE](spice-generic.md), [includes](../../input/includes-and-libraries.md)

Differences from [generic SPICE](spice-generic.md).

## Lexical

- Inline comment: `$` (white-space preceded). `;` is **not** a comment.
- Expressions in single quotes `'…'`; braces are not used.
- Scale suffix `X` = 1e6 is accepted in addition to `MEG`.

## Statements

| Statement | Handling |
| --- | --- |
| `.subckt name ports… param=val…` | Parameters follow ports without a keyword (`PARAMS:` also tolerated). |
| `.lib 'file' entry` | Include section `entry` of `file`. |
| `.lib entry` … `.endl [entry]` | Section definition inside a library file. |
| `.inc 'file'` / `.include 'file'` | Include. |
| `.option search='dir'` | Adds an include search directory. |
| `.option scale=s` | Geometry scaling ([values](../values-units-expressions.md#geometry-scaling)). |
| `.option …` (any other) | Kept as a [setting](../../comparison/options-and-parameters.md#reading), as in generic SPICE. |
| `.prot` / `.unprot`, `.protect` / `.unprotect` | Skipped as encrypted. |
| `.alter` | Stops reading (`LEX-I-ALTER`). |
| `.hdl 'file'` | Recorded like `ahdl_include`; not parsed. |
| `.if (cond)` / `.elseif` / `.else` / `.endif` | [Conditional blocks](../lexical-rules.md#conditional-blocks), chosen per instance when they depend on the parameters of the cell. |
| `.param f(x)='…'` | User function ([expressions](../values-units-expressions.md#expressions), REQ-PAR-026). |
| `.data` … `.enddata` | Skipped. |
| `.connect n1 n2` | Net short (alias), as in Eldo. |
| `M` element whose master is a subckt | Macro-model, black box ([device classification](../device-classification.md#macro-models-and-black-boxes)). |
| `nch.1`, `nch.2` model bins | Grouped into family `nch`. |

## Multiplier

`m=` (or `M=`) on any element and on `X` instances is the multiplicity. For
instances, the multiplier propagates to every device inside when flattening
(product of nested multipliers).

## Example

```spice
* sense amplifier
.lib '/pdk/models/hspice/top.lib' tt
.param wsa=0.8u
.subckt sa t b en vdd vss
MN1 t b tail vss nch_svt w='wsa' l=40n nf=2  $ cross-coupled
MN2 b t tail vss nch_svt w='wsa' l=40n nf=2
MN3 tail en vss vss nch_svt w=1.6u l=40n m=2
.ends sa
```

## Fixtures

`testdata/parse/hspice/`: `dollar-comments`, `lib-sections`, `option-search`,
`option-scale`, `options-all`, `prot-block`, `alter`, `if-blocks`, `binned-models`,
`macro-model-m`, `multiplier-propagation`, `if-instance`, `param-functions`.
