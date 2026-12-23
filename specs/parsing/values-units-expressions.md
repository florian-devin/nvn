# Values, units and expressions

> Status: Draft
> Related: [lexical rules](lexical-rules.md), [normalisation](../comparison/normalization.md),
> [parameter diff](../comparison/parameter-diff.md)

## Value

```go
type Value struct {
    Raw    string      // text as written, for display and source view
    Num    float64     // SI value when numeric
    IsNum  bool
    Expr   *expr.Node  // parsed expression when not a literal
    Str    string      // for non-numeric values (model names, strings)
}
```

## Numbers and scale suffixes

A number is `[+-]?(\d+\.?\d*|\.\d+)([eE][+-]?\d+)?` followed by an optional
scale suffix and optional unit letters.

### SPICE family (case-insensitive)

| Suffix | Factor | | Suffix | Factor |
| --- | --- | --- | --- | --- |
| `T` | 1e12 | | `M` | 1e-3 |
| `G` | 1e9 | | `MIL` | 25.4e-6 |
| `MEG` | 1e6 | | `U` | 1e-6 |
| `X` (hspice only) | 1e6 | | `N` | 1e-9 |
| `K` | 1e3 | | `P` | 1e-12 |
| | | | `F` | 1e-15 |
| | | | `A` | 1e-18 |

- Longest match first: `MEG` and `MIL` before `M`.
- Power-of-ten suffixes are applied to the decimal exponent before
  conversion: `10u` is exactly the double nearest to 1e-5.
- Letters after a suffix are ignored: `10pF` = 10e-12, `1kohm` = 1e3,
  `5meg` = 5e6.
- A trailing `F` alone is **femto** (`1F` = 1e-15), as in every SPICE.

### Spectre (case-sensitive)

| Suffix | Factor | | Suffix | Factor |
| --- | --- | --- | --- | --- |
| `T` | 1e12 | | `c` | 1e-2 |
| `G` | 1e9 | | `m` | 1e-3 |
| `M` | 1e6 | | `u` | 1e-6 |
| `K`, `k` | 1e3 | | `n` | 1e-9 |
| `%` | 1e-2 | | `p` | 1e-12 |
| | | | `f` | 1e-15 |
| | | | `a` | 1e-18 |

- **REQ-PAR-020** `M` MUST mean mega in Spectre and milli in the SPICE family.
  This is the classic cross-dialect trap and has dedicated tests.
- Unexpected letters after a Spectre number raise `VAL-W-TRAILING-UNIT` and are
  ignored.

## Geometry scaling

- **REQ-PAR-021** A `scale` option (`.option scale=…` in the SPICE family,
  `options … scale=…` in Spectre) MUST be applied to MOS geometric instance
  parameters during elaboration: `w`, `l` × s; `ad`, `as` × s²; `pd`, `ps` × s.
  `scalm` (model scaling) is ignored with `VAL-I-SCALM`.
- CDL `*.SCALE MICRON` means geometric values without a scale suffix are in
  micrometres (areas in µm²); `*.SCALE METER` is the default.
- The comparison option `apply_scale` (default on) allows turning this off.
- **REQ-PAR-024** Layout extractions often rely on a `scale` option defined
  in a test bench that is not part of the compared files (Magic sky130 output
  writes `w=0.65 l=0.15` or `w=1.5e+06u`, meant for `.option scale=1e-6` or
  a smaller unit). The netlist option `scale` (per side,
  `[netlist.a] scale = 1e-6`, or `--set netlist.b.scale=1e-6`) supplies it when
  the files do not. When MOS widths or lengths look implausible (below
  1e-9 m or above 1e-3 m after scaling), `VAL-W-SUSPICIOUS-GEOMETRY`
  suggests setting `scale`.

## Parameters and scopes

| Source | SPICE family | Spectre |
| --- | --- | --- |
| Global | `.param a=1 b='a*2'` | `parameters a=1 b=a*2` at top level |
| Subcircuit defaults | `.subckt inv a y w=1u` (also `PARAMS:` / `PARAM:`) | `parameters w=1u` inside the subckt, or on the `subckt` line |
| Instance overrides | `X1 a y inv w=2u` | `I1 (a y) inv w=2u` |
| Command line | `-D w=2u` | same |

- **REQ-PAR-022** Resolution order for a name used inside a subcircuit:
  instance override → subcircuit default → enclosing scopes → global →
  command-line override (`-D` replaces a global value before evaluation).
  The *enclosing scopes* are those of the cells a nested definition is
  written in, innermost first, with the values of the enclosing instance:
  in `.subckt outer a w=5`, a nested `inner` that does not define `w` reads
  5, or 2 under `X1 a outer w=2`, whatever the global `w`. The parameters
  of a calling cell that does not enclose the definition are not visible.
  This is the Spectre rule ("subcircuit definitions inherit parameters from
  their parent"). ngspice (checked with version 42) looks through the
  calling cells instead: the two agree when a nested cell is instantiated
  directly in the cell that defines it and that cell defines the parameter.
- The innermost definition of a name always wins, which is what HSPICE does
  with `.option parhier=local`. The HSPICE manual (release 1998.2) gives
  `parhier=global` as the default: a global `.param` then replaces the
  subcircuit defaults of the same name. nvn does not apply `parhier`.
- Instance override expressions are evaluated in the **caller's** scope, also for
  names the instance sets itself: `X1 a y inv w='w*2' l='w*3'` uses the
  caller's `w` in both. A
  name the caller's scope does not define may refer to another parameter of
  the same instance (xschem writes `W=2 nf=1 ad='int((nf+1)/2) * W/nf * 0.29'`).
- In the parsed netlist, expressions are evaluated when they only use
  global parameters, functions and literals; expressions that use subcircuit
  parameters are kept for elaboration, where they are evaluated per instance.
  Bare names that no scope defines are kept as strings on model parameters
  (`type=n`) and on positional values, and reported on element parameters.
- `-D NAME=VALUE` is recorded in the netlist options as `define.<name>`.
- **REQ-PAR-027** The branch of a conditional block written in a cell
  MUST be chosen for each instance when its condition depends on the
  parameters of the cell
  ([conditional blocks](lexical-rules.md#conditional-blocks)).
- Subcircuits instantiated with different parameter values produce different
  cell **variants** after elaboration.

## Expressions

Supported syntax, common to all dialects (quoted `'…'`, braced `{…}` or
bare):

- literals with scale suffixes, identifiers (parameters), parentheses;
- operators by precedence: unary `- + !`; `**` and `^` (power); `* /`;
  `+ -`; `< <= > >=`; `== !=`; `&&`; `||`; `?:`;
- functions: `abs sqrt exp log ln log10 db pow pwr pwrs hypot fmod min max
  dmin dmax int trunc nint floor ceil round sgn sign stp uramp sin cos tan
  asin acos atan arctan atan2 sinh cosh tanh asinh acosh atanh`. `nint`
  rounds halves to the even integer, as ngspice does; `sign(x,y)` is `|x|`
  with the sign of `y`;
- choices: `if(c,a,b)`, `valif(c,a,b)` and `ternary_fcn(c,a,b)` are
  `c ? a : b`: only the argument chosen is evaluated;
- `limit(x,min,max)` is the middle one of its three values; with two
  arguments it is the statistical `limit(nominal,variation)`;
- `table(x,x1,y1,x2,y2,…)` interpolates between the points and is constant
  outside them; the abscissas must not decrease;
- statistical functions return their **nominal** value: `agauss(n,…)`,
  `gauss(n,…)`, `aunif(n,…)`, `unif(n,…)`, `lognorm(n,…)`, Spectre
  `gauss(…)` inside `statistics` blocks is ignored;
- **REQ-PAR-026** user functions MUST be read from `.func f(x) {…}`,
  `.param f(x)='…'` (HSPICE, also among other parameters of the statement)
  and Spectre `real f(real x) { return …; }`. A function defined in a
  subcircuit belongs to it and to the cells nested in it; the others are
  global. They may call each other, and a user function hides the built-in
  one of the same name. The names of a Spectre function and of its arguments
  are case-sensitive. Its body sees its arguments, then the parameters in scope where it
  is called. A Spectre body that is not one `return` statement raises
  `PAR-W-UNSUPPORTED`.

Evaluation rules:

- Lazy, memoised per scope; cycles raise `EXPR-E-CYCLE`.
- **REQ-PAR-023** An expression that cannot be evaluated (undefined name,
  unsupported function) MUST NOT stop loading: the value keeps its raw text,
  warning `EXPR-W-UNDEFINED` is raised (not an error), and comparison falls back to
  comparing the normalised expression text. An expression whose result is
  not a finite number (`1/0`, `sqrt(-1)`, `atanh(1)`) cannot be evaluated.
- **REQ-PAR-025** When only some names of an expression are undefined, the
  others MUST be replaced by their values during elaboration: `k*number` in
  an instance with `k=3` is kept as `3*number`, so that an instance with
  `k=5` on the other side differs. A name whose own definition uses an
  undefined name is replaced by that definition, in the scope where it was
  written (`k='3*number'` gives `3*number`), unless the result exceeds
  10,000 nodes. A call of a user function is replaced by its body, so that
  `f(number)` differs when the two sides define `f` differently, and a
  choice whose condition is known by the value chosen. Arguments of functions nvn does not know, `v(vdd)`, are
  kept as written: they may name nets.
- The parameters of the top cell (its header and its `.param` statements)
  are in scope for its elements, with their default values; `-D` replaces
  them too, as no instance sets them.
- Limits: expression length 64 KiB, nesting depth 256, parameter reference
  chain depth 1,000.

## Display format

- Numbers are shown in engineering notation with SPICE suffixes and at most
  4 significant digits: `420n`, `1.6u`, `18.40f`, `2.1e-14` for values outside
  the suffix range.
- Units are appended where the kind makes them unambiguous: resistance `Ω`,
  capacitance `F` (with `fF`/`aF`/`pF` unit selection in the capacitance view),
  inductance `H`.
- Raw text is always available on hover and in the source panel.
