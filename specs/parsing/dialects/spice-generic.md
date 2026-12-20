# Dialect: generic SPICE (`spice`)

> Status: Draft
> Related: [lexical rules](../lexical-rules.md), [device classification](../device-classification.md),
> [HSPICE](hspice.md), [Eldo](eldo.md), [CDL](cdl.md), [DSPF](dspf.md)

The baseline of the SPICE family. Covers ngspice, PSpice-style and "plain"
SPICE netlists. HSPICE, Eldo, CDL and DSPF are described as **differences**
from this file.

## Lexical

- Title line: `auto` rule ([lexical rules](../lexical-rules.md#title-line)).
- Full-line comment `*`; inline comments `$` and `;` (white-space preceded).
- Continuation `+`. Case-insensitive.
- Expressions in `{…}` or `'…'`.

## Statements

| Statement | Handling |
| --- | --- |
| Element lines (`M R C L K D Q J V I E F G H X B …`) | Parsed per [device classification](../device-classification.md). |
| `.subckt name ports… [params]` / `.ends [name]` | Definition. `PARAMS:` keyword before parameters is accepted. Nested definitions are allowed and scoped to the parent. |
| `X… nodes… name [PARAMS:] [params]` | Instance. |
| `.model name type [(] params [)]` | Model; parentheses optional. |
| `.param` / `.params` | Parameters. |
| `.func name(args) = expr` / `.func name(args) {expr}` | User function for expressions. |
| `.global nets…` | Global nets. |
| `.include` / `.inc` / `.lib` / `.endl` | See [includes](../../input/includes-and-libraries.md). |
| `.option` / `.options` / `.opt` / `.opts` | Every option is kept as a [setting](../../comparison/options-and-parameters.md#reading) (REQ-PAR-060); `scale`, `scalm` and `search` are also applied. Options are flags or `name=value` pairs whose value is one token (or quoted), so `.option scale=1e-6 post` gives `scale` and the flag `post`. |
| `.temp t…` | Kept as the option `temp` (raw value list). |
| `.title`, analysis statements | Ignored and counted. |
| `.end`, `.control`/`.endc`, `.if`… | See [lexical rules](../lexical-rules.md#control-statements). |
| Analysis/output statements | Ignored. |
| Anything else starting with `.` | `PAR-W-UNSUPPORTED`, ignored. |

## Example

```spice
Inverter test
.param wn=0.42u
.subckt inv a y vdd vss PARAMS: w=1u
MN1 y a vss vss nch w={w} l=40n
MP1 y a vdd vdd pch w={2*w} l=40n
.ends inv
X1 in out vdd 0 inv PARAMS: w={wn}
.end
```

## Fixtures

`testdata/parse/spice/`: `title-auto`, `continuation-comments`, `params-braces`,
`nested-subckt`, `func`, `control-block`, `rc-value-vs-model`,
`temp-param-override`.
