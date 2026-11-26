# Device classification

> Status: Draft
> Related: [IR](intermediate-representation.md), [dialects](dialects/), [matching](../comparison/matching.md)

Classification decides, for every element: its **device kind**, its **model**,
its **pins with roles**, which pins are **permutable**, and whether it is
**parasitic**.

## SPICE family element prefixes

| Prefix | Element | Nodes | Master | Positional value | Kind |
| --- | --- | --- | --- | --- | --- |
| `M` | MOSFET | 4 (3–6 accepted) | model (or macro-model subckt) | — | `nmos` / `pmos` |
| `R` | resistor | 2 | optional model | resistance | `res` |
| `C` | capacitor | 2 | optional model | capacitance | `cap` |
| `L` | inductor | 2 | optional model | inductance | `ind` |
| `K` | mutual inductance | — (two `L` names) | — | coupling | `mutual` |
| `D` | diode | 2 | model | — | `diode` |
| `Q` | BJT | 3–4 | model | — | `bjt` |
| `J` | JFET | 3 | model | — | `jfet` |
| `V`, `I` | independent source | 2 | — | DC/transient spec | `vsrc`, `isrc` |
| `E`, `F`, `G`, `H` | controlled source | 2 + control | — | gain | `ctrl` |
| `X` | subcircuit instance | n | subckt name | — | instance or `blackbox` |
| `B`, `S`, `W`, `T`, `U`, `O`, `Y`, `Z` | behavioural, switch, line, other | n | varies | varies | `other` |

### Splitting nodes, master and value

- **REQ-PAR-030** For `M`, `D`, `Q`, `J` and `X`: tokens before the first
  `name=value` token (or the CDL `/` separator, or a CDL `$` extension) are
  nodes followed by the master; the last of them is the master. For `X`, CDL's
  ` / cell` form is honoured.
- **REQ-PAR-031** For `R`, `C`, `L`, the tokens after the two nodes are read
  as: a number → value; a name that is a known model → model; a name that is a
  known parameter or a quoted/braced expression → value; otherwise a name
  followed by a value or by geometric parameters (`w`, `l`) → model; otherwise
  → value expression with `PAR-W-AMBIGUOUS-VALUE`.
- A named value parameter (`r=`, `c=`, `l=`, `value=`) overrides a positional
  value; having both raises `PAR-W-DUPLICATE-VALUE`.

## Spectre masters

`name (nodes) master params` — the master is resolved in this order:

1. a subcircuit → instance;
2. a model → device of the model's kind;
3. a built-in primitive: `resistor`, `capacitor`, `inductor`,
   `mutual_inductor`, `vsource`, `isource`, `vcvs`, `vccs`, `ccvs`, `cccs`,
   `diode`, `bsource`, `switch`, `port`, `iprobe`;
4. otherwise a black box with `PAR-W-UNKNOWN-MASTER`.

## Model kinds

| Model type (any dialect) | Kind |
| --- | --- |
| `nmos`; Spectre MOS model families (`bsim3v3`, `bsim4`, `bsimsoi`, `bsimcmg`, `psp103`, `hisim2`, `mos1`…) with `type=n` | `nmos` |
| `pmos`; same with `type=p` | `pmos` |
| `r`, `res`, `resistor` | `res` |
| `c`, `cap`, `capacitor` | `cap` |
| `l`, `ind`, `inductor` | `ind` |
| `d`, `diode` | `diode` |
| `npn`, `pnp`, Spectre `bjt`/`vbic`/`hicum` | `bjt` |
| `njf`, `pjf`, `jfet` | `jfet` |

- HSPICE binned models `nch.1`, `nch.2`, … form the family `nch`; an instance
  referencing `nch` uses the family's type.
- **REQ-PAR-032** When a model's definition is not loaded (model library
  missing, skipped or declarations-only without that model), the kind comes
  from the ordered `device_type_rules` (regular expression on the model name →
  kind). Defaults:

  ```toml
  [[device_type_rules]]   # first match wins
  match = '(?i)^(n|nch|nmos|nfet|nlvt|nsvt|nhvt)'
  kind  = "nmos"
  [[device_type_rules]]
  match = '(?i)^(p|pch|pmos|pfet|plvt|psvt|phvt)'
  kind  = "pmos"
  ```

  For an `M` element with no matching rule the kind is `mos` (polarity
  unknown) and `PAR-W-UNKNOWN-POLARITY` is raised.

## Macro-models and black boxes

PDKs often wrap transistors in subcircuits (`.subckt nch_mac d g s b w=… l=…`)
and some simulators allow an `M` element to reference such a subcircuit.

- **REQ-PAR-033** A subcircuit is a **black box** (treated as one device of
  kind `blackbox`, or of the model kind for macro-models) when any of:
  - it is undefined (`PAR-W-UNDEFINED-SUBCKT`);
  - it was read in declarations-only mode;
  - it is referenced by an `M`, `R`, `C`, `D` or `Q` element (macro-model);
  - its name matches `blackbox_cells` (user globs);
  - it is in an encrypted block.
- A macro-model referenced by `M` takes its kind from `device_type_rules`
  applied to the subcircuit name.

## Pin roles and permutability

| Kind | Roles (canonical order) | Permutable groups |
| --- | --- | --- |
| `nmos`, `pmos`, `mos` | `d g s b` (+ `e` for 5/6-terminal) | `{d, s}` |
| `res`, `cap`, `ind` | `p n` | `{p, n}` |
| `diode` | `a k` | — |
| `bjt` | `c b e` (+ `s`) | — |
| `jfet` | `d g s` | `{d, s}` |
| `vsrc`, `isrc` | `p n` | — |
| `ctrl` | `p n cp cn` | — |
| `blackbox`, subckt instance | port names of the cell (or `1…n`) | from `pin_swap` config, e.g. `nand2 = [["a","b"]]` |
| `other` | `1…n` | — |

- **REQ-PAR-034** A 3-terminal MOS gets an implicit bulk role `b` connected to
  a placeholder net `<unconnected>`; the difference to a 4-terminal device is
  reported as a pin difference, not as a different device kind.

## Parasitic elements

- **REQ-PAR-035** An `R`, `C` or `L` element is **parasitic** when any of:
  - it is inside a DSPF `*|NET` section;
  - it was read from a file whose header banner identifies an extraction tool
    and it has no model;
  - one of its nodes is a sub-node (contains the DSPF delimiter, or matches
    `subnode_pattern`, default `^(.+)[:#](\d+)$`);
  - its name matches `parasitic_name_patterns` (defaults: `^[rc]_?\d+$`,
    `^[rc]_par`, `^rr\d+$`, `^cc\d+$`, case-insensitive).
- All rules are configurable; the side summary reports how many elements were
  classified as parasitic and by which rule.
