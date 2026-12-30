# Query language

> Status: Draft
> Related: [filtering overview](overview.md), [values](../parsing/values-units-expressions.md),
> [parameter diff](../comparison/parameter-diff.md)

One language filters devices, nets, capacitance pairs and subcircuits, in the
UI (`/` focuses the query box), in batch mode (`--view`, `--scope`) and in
waivers (`query = …`). It is implemented once in `internal/query`.

## Quick examples

| Intent | Query |
| --- | --- |
| NMOS under `XI3` whose `w` changed by more than 5 % | `type:nmos path:XI3 delta.w>5%` |
| Missing transistors | `status:a-only type:mos` |
| Devices of any `nch_*` model shorter than 50 nm | `model:nch_* l<50n` |
| Devices whose gate is on a word line | `pin.g:WL*` |
| Only `w` changed | `changed:w -changed:l,nf,m` |
| Instance names by regular expression | `name~/^XI3\.M[0-9]+$/` |
| Resistors or capacitors coming from the PEX files | `(type:res OR type:cap) b.file:*pex*` |
| Big unwaived differences | `status:mismatch delta>10% -waived:true` |
| Devices created by merging | `merged>1` |
| `w` between 1 µm and 2 µm on side B | `b.w:1u..2u` |
| Capacitance: bit-line pairs changed by more than 2 % | `net:BL* delta>2%` |
| Capacitance: one specific pair | `pair:SA_t,SA_b` |
| Models: `vth0` of NMOS bins moved by more than 1 % in fast corners | `type:nmos section:f* delta.vth0>1%` |
| Nets matched only by vote | `method:vote` |

## Syntax

```ebnf
query      = or_expr ;
or_expr    = and_expr { ( "OR" | "|" ) and_expr } ;
and_expr   = unary { [ "AND" | "&" ] unary } ;      (* juxtaposition means AND *)
unary      = ( "NOT" | "-" | "!" ) unary | primary ;
primary    = "(" or_expr ")" | predicate | text ;
predicate  = field op operand ;
field      = ident { "." ident } ;
op         = ":" | "=" | "!=" | "<" | "<=" | ">" | ">=" | "~" | "!~" ;
operand    = value { "," value } | value ".." value ;
value      = quoted | regex | number | word ;
regex      = "/" { char } "/" [ "i" ] ;
quoted     = '"' { char | '\"' } '"' ;
number     = decimal [ suffix ] [ "%" ] ;
text       = word | quoted ;
```

- Keywords `AND`, `OR`, `NOT` are case-insensitive. Precedence: `NOT` > `AND`
  > `OR`. White space between terms means `AND`.
- A bare `text` term is a free-text search: it matches when any text field of
  the row (names, paths, models, nets) contains it, case-insensitively; it may
  use glob wildcards.

## Operators

| Operator | Text fields | Numeric fields | Boolean fields |
| --- | --- | --- | --- |
| `:` | Glob match (`*` any characters, `?` one character, `[abc]` set), case-insensitive. A list `a,b,c` means any of them. | Equal (same as `=`); `x..y` inclusive range. | `true`/`false`/`yes`/`no` |
| `=` / `!=` | Exact equality (no wildcards). | Equal within 1e-9 relative. | same |
| `<` `<=` `>` `>=` | Not allowed (error). | Numeric comparison. | Not allowed. |
| `~` / `!~` | Regular expression (RE2), case-sensitive unless `/…/i`. | Not allowed. | Not allowed. |

- Numbers accept SPICE scale suffixes, case-insensitive, with `meg` for 1e6
  and `m` for 1e-3 (`420n`, `1.6u`, `5meg`), and units after the suffix are
  ignored (`2fF`). A trailing `%` divides by 100 and is used with `delta`
  fields.
- **REQ-FLT-010** Text matching follows the comparison's name-case rule: it is
  case-insensitive unless `name_case = sensitive`.
- Glob `*` also matches hierarchy separators: `path:XI3.*` matches every
  device below `XI3`.

## Fields — Devices view

Unqualified fields match **either side**; prefix `a.` or `b.` to target one
side (`a.name`, `b.model`, `b.w`).

| Field | Type | Meaning |
| --- | --- | --- |
| `status` | enum | `identical`, `mismatch`, `conn`, `a-only`, `b-only`, `waived`. Aliases: `same`→`identical`, `param`→`mismatch`, `missing`→`a-only`, `extra`/`new`→`b-only`. |
| `type` (alias `kind`) | enum | `nmos`, `pmos`, `mos` (any MOS), `res`, `cap`, `ind`, `diode`, `bjt`, `jfet`, `blackbox`, `other`. |
| `name` | text | Instance name (last path component), A or B. |
| `path` | text | Full hierarchical path. `path:XI3` matches `XI3` and everything below it. |
| `cell` | text | Cell that contains the device (per-subcircuit mode: the cell pair). |
| `model` | text | Model or black-box cell name. |
| `net` | text | Any pin's net. |
| `pin.<role>` | text | Net on a pin role: `pin.g`, `pin.d`, `pin.s`, `pin.b`, `pin.p`, … (`pin.sd` = `d` or `s`). |
| `changed` | text list | Names of differing parameters. |
| `delta` | number | Largest relative difference over compared parameters (`delta>5%`). |
| `delta.<param>` | number | Relative difference of one parameter. |
| `absdelta.<param>` | number | Absolute difference (`absdelta.w>10n`). |
| `<param>` or `param.<param>` | number/text | Parameter value, e.g. `w`, `l`, `nf`, `m`, `r`, `c`. `param.` is required when the parameter name collides with a field name. |
| `has` | text | Device has the parameter: `has:ad`. |
| `merged` | number | Number of origin elements (1 when not merged). |
| `method` | enum | Pairing method ([matching](../comparison/matching.md#pairing-methods)); `manual` for [manual pairs](../comparison/matching.md#manual-device-pairs), `unmatched` for one-sided rows. |
| `group` | number | [Interchangeable group](../comparison/matching.md#interchangeable-groups), 0 for none: `group>0` lists the devices that nothing tells apart, `group:3` one group. |
| `waived` | boolean | Covered by a waiver. |
| `modelchanged` | boolean | The model cards of the pair differ ([REQ-CMP-090](../comparison/model-libraries.md#model-cards-in-netlist-comparisons)). |
| `file`, `line` | text, number | Source location. |

## Fields — Capacitance view

| Field | Type | Meaning |
| --- | --- | --- |
| `net` | text | Either net of the pair. |
| `pair` | text list | `pair:X,Y` — unordered pair, each glob matching a different net. |
| `c` / `c.a` / `c.b` | number | Total capacitance (either side / A / B), in farads with suffixes (`c.b>5f`). |
| `count` / `count.a` / `count.b` | number | Number of capacitors aggregated. |
| `delta`, `absdelta` | number | Relative / absolute change. |
| `factor` | text | Common factor of values that cannot be evaluated (`factor:number`); `c` and `absdelta` are then multiples of it. |
| `outside` | boolean | Outside tolerance. |
| `ground` | boolean | One net is a ground net. |
| `unmatched` | boolean | A net of the pair is not paired. |

## Fields — Net mapping view

| Field | Type | Meaning |
| --- | --- | --- |
| `net`, `a.net`, `b.net` | text | Net names (aliases included). |
| `method` | enum | `anchor-name`, `anchor-port`, `anchor-user`, `topology`, `tie-break`, `vote`, `unmatched`. |
| `port`, `global` | boolean | Net is a port / global. |
| `pins`, `pins.a`, `pins.b` | number | Number of connected device pins. |
| `ctotal`, `ctotal.a`, `ctotal.b` | number | Total capacitance of the net. |
| `rtotal`, `rtotal.a`, `rtotal.b` | number | [Total resistance](../comparison/resistance.md) of the net, in ohms with suffixes (`rtotal.b>1k`). |
| `rdelta` | number | Absolute relative change of the total resistance (infinite for a net with resistance on side B only). |
| `routside` | boolean | Total resistance outside tolerance (unwaived). |
| `subnodes` | number | Sub-nodes folded into the net (side B usually). |
| `group` | number | [Interchangeable group](../comparison/matching.md#interchangeable-groups), 0 for none. |

## Fields — Subcircuits view

`cell`, `a.cell`, `b.cell` (text), `status` (`identical`, `differs`,
`a-only`, `b-only`, `unused`), `differences`, `devices`, `instances` (number).

## Fields — Models view

Library mode ([model libraries](../comparison/model-libraries.md)).
Unqualified fields match either side; `a.` / `b.` target one side.

| Field | Type | Meaning |
| --- | --- | --- |
| `status` | enum | As in the Devices view (`conn` never occurs). |
| `kind` | enum | `section`, `param`, `model`, `family`, `subckt`, `encrypted`, `ahdl`. |
| `section` | text | Section name (A or B). In grouped rows, any section where the item differs. |
| `name` | text | Model, bin, parameter, cell or file name. Unqualified, it also matches the item name (a bin's family, an A model mapped to another B name); `a.name` / `b.name` match the name on that side only. |
| `family` | text | Bin family (`family:nch`); a model that is not a bin is its own family. |
| `type` | enum | Device kind of a model, as in the Devices view. |
| `mtype` | text | Raw model type (`nmos`, `bsim4`, `psp103`, …). |
| `structural` | boolean | Type, level or version differs. |
| `exprchanged` | boolean | A parameter's expression changed while its value did not. |
| `changed`, `delta`, `delta.<param>`, `absdelta.<param>` | as Devices | Over the model's or section parameter's values. |
| `<param>` or `param.<param>` | number/text | Card parameter value (`vth0>0.4`, `b.lmin<30n`). |
| `has` | text | Card has the parameter. |
| `sections` | number | Grouped rows: number of sections where the item differs. |
| `waived` | boolean | Covered by a waiver. |
| `file`, `line` | text, number | Source location. |

## Fields — Settings view

Simulator options and global parameters
([options and parameters](../comparison/options-and-parameters.md)).
Unqualified fields match either side; `a.` / `b.` target one side.

| Field | Type | Meaning |
| --- | --- | --- |
| `status` | enum | `identical`, `mismatch`, `a-only`, `b-only`, `waived` (aliases as in the Devices view). |
| `kind` | enum | `option`, `param`. |
| `name` | text | Setting name. |
| `value` | text | Effective value as written (`flag` for a flag). |
| `delta` | number | Relative difference of numeric values. |
| `flag` | boolean | The setting is a flag on a side. |
| `overridden` | boolean | A side has more than one definition. |
| `ignored` | boolean | Removed by `ignore_options` or `ignore_global_params`. |
| `library` | boolean | A global parameter defined in a model library file (rows exist only with `compare_library_params`). |
| `waived` | boolean | Covered by a waiver. |
| `dialect` | enum | Dialect of the effective definition. |
| `file`, `line` | text, number | Location of the effective definition. |

As in the Devices view, a query without a `status` clause selects the
rows that are not `identical`.

## Fields — scope filters

Only pre-comparison fields: `name`, `path`, `cell`, `type`, `model`, `net`,
`pin.<role>`, parameters, `has`, `file`, `line`, plus `side` (`a`/`b`).

## Errors and assistance

- **REQ-FLT-011** Parse and type errors MUST report the character range and a
  message, with a suggestion for unknown fields ("Unknown field `modle`. Did
  you mean `model`?") and for wrong operators ("`w` is numeric: use `<`, `>`,
  `=` or a range").
- An invalid query never clears the table: the last valid query stays applied
  and the query box shows the error.
- The query box offers completion of field names, enum values, model names,
  parameter names and net names (prefix search, top 20), and highlights
  fields, operators, values and errors.

## Implementation notes

- Pipeline: lexer → Pratt parser → AST → type check against the view's schema
  → compiled predicate over the result store's columns. Free text and globs
  compile to lower-cased substring or glob automata; numeric predicates read
  precomputed columns.
- The same package serves the API, batch mode and waivers; the front end only
  tokenises for highlighting and asks the server to validate
  ([HTTP API](../api/http-api.md)).
- Golden tests in `testdata/query/` cover parsing (AST), error messages and
  evaluation on a small fixed result.

Implemented in M5 (`internal/query`): a recursive-descent parser (the
grammar has three precedence levels), the type check with suggestions
(Levenshtein distance ≤ 2) for unknown fields, enum values and
parameters, compilation to a predicate over a store through a `Binder`
interface, and completion. Unknown bare names are parameters only when
the result has them; scope filters checked before reading accept any name
that is not close to a field name as a parameter. `delta` compares the
absolute relative difference; `absdelta` the absolute difference. The
glob matcher folds ASCII case only. The front end tokenises the query for
highlighting and facet sync (`web/src/lib/queryText.ts`).

Implemented in M6: the Capacitance, Net mapping and Subcircuits schemas.
Per-side numeric fields accept both `a.c` and `c.a` (`count`, `pins`,
`ctotal`, `rtotal` likewise; other arguments are refused). `pair:X,Y` takes exactly
two values, each glob matching a different net of the pair; `pair=X,Y`
compares exactly. Capacitance `delta` is the absolute relative change and
is infinite for new pairs. Net mapping `method` accepts the aliases
`name`, `port`, `user`, `auto` and `auto-mapped` (every automatic
method); `subnodes` counts the names merged into the net on both sides.
Subcircuits rows also have a `path` field.
