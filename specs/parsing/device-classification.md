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
- A named value parameter (`r=` or `resistance=` for R, `c=` or
  `capacitance=` for C, `l=` or `inductance=` for L, `value=` for all)
  overrides a positional value; having both raises `PAR-W-DUPLICATE-VALUE`.
  On R and C, `l=` is a length.
- Because models and parameters may be defined after the element or in
  another file, this decision is taken once every file of the side is
  merged ([chunked parsing](chunked-parsing.md#phase-4--merge-ordered)).
- A trailing number on `D`, `Q` and `J` is the area (parameter `area`).
- `V`, `I`, `B` and controlled sources keep their specification and
  behavioural expressions as written (they use node voltages); `E`/`G` with
  four nodes and a number, and `F`/`H` with a controlling source and a
  number, record the gain as the value.
- The parsed netlist records on each element its kind as far as parsing can
  tell (`kind` in `nvn parse --json`): kinds of this table, `instance` for an
  `X` element of a defined subcircuit with a body, or `blackbox`.

## Spectre masters

`name (nodes) master params` — the master is resolved in this order:

1. a subcircuit → instance;
2. a model → device of the model's kind;
3. a built-in primitive: `resistor`, `capacitor`, `inductor`,
   `mutual_inductor`, `vsource`, `isource`, `vcvs`, `vccs`, `ccvs`, `cccs`,
   `diode`, `bsource`, `switch`, `port`, `iprobe` (and the others listed in
   the [Spectre dialect](dialects/spectre.md#implementation-notes-m3));
4. a name matching `device_type_rules` (a PDK device without definition);
5. otherwise a black box with `PAR-W-UNKNOWN-MASTER`.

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
  match = '(?i)(^|[_.])(nfet|nmos|nch)([_.]|$)|^(n|nch|nmos|nfet|nlvt|nsvt|nhvt)([_.0-9]|$)'
  kind  = "nmos"
  [[device_type_rules]]
  match = '(?i)(^|[_.])(pfet|pmos|pch)([_.]|$)|^(p|pch|pmos|pfet|plvt|psvt|phvt)([_.0-9]|$)'
  kind  = "pmos"
  ```

  The first alternative matches PDK device names found in the
  [test corpus](../quality/test-corpus.md): `sky130_fd_pr__nfet_01v8`,
  `sky130_fd_pr__pfet_g5v0d10v5`, `sg13_lv_nmos`, `sg13_hv_pmos`. The second
  matches short model names (`n`, `nch`, `nch_svt`, `nch.3`, `p18`); it must
  be followed by a separator, a digit or the end of the name, so that cells
  such as `nand2_x0` or `nor2` are not taken for transistors.

  For an `M` element with no matching rule the kind is `mos` (polarity
  unknown) and `PAR-W-UNKNOWN-POLARITY` is raised.

## Macro-models and black boxes

PDKs often wrap transistors in subcircuits (`.subckt nch_mac d g s b w=… l=…`)
and some simulators allow an `M` element to reference such a subcircuit. Open
PDKs instantiate their transistors with `X` lines: sky130 netlists use
`X0 Y A VGND VNB sky130_fd_pr__nfet_01v8 w=… l=…` with no definition of the
device subcircuit, and IHP SG13G2 test netlists define
`.subckt sg13_lv_nmos s g d b` wrapping a single `M` element.

- **REQ-PAR-033** A subcircuit is a **black box** (treated as one device of
  kind `blackbox`, or of the model kind for macro-models) when any of:
  - it is undefined (`PAR-W-UNDEFINED-SUBCKT`, except for names that match
    `device_type_rules`, which are recognised devices);
  - it was read in declarations-only mode;
  - it is referenced by an `M`, `R`, `C`, `D` or `Q` element (macro-model);
  - its name matches `blackbox_cells` (user globs);
  - its name matches a `device_type_rules` entry (**PDK device wrapper**),
    whether it is instantiated by `M` or by `X`, defined or not;
  - its definition is empty (`.subckt name pins` directly followed by `.ends`,
    as written by Magic for abstract views) — `PAR-I-EMPTY-SUBCKT`;
  - it is in an encrypted block.
- **REQ-PAR-036** A macro-model or PDK device wrapper becomes **one device**
  whose kind comes from `device_type_rules` applied to the subcircuit name and
  whose pins take the roles of that kind by position (`d g s b` for MOS; the
  wrapper's own port order `s g d b` is equivalent because `d` and `s` are
  permutable). It is never flattened, so `X0 … sky130_fd_pr__nfet_01v8` on one
  side and `M1 … nch` on the other compare as two MOS devices.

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
| `blackbox`, subckt instance | port names of the cell (or `1…n`) | from the `pin_swap` option, e.g. `PULLMOS:1/3` |
| `other` | `1…n` | — |

- **REQ-PAR-034** A 3-terminal MOS gets an implicit bulk role `b` connected to
  a placeholder net `<unconnected>`; the difference to a 4-terminal device is
  reported as a pin difference, not as a different device kind.

- **REQ-PAR-037** `pin_swap` declares permutable pins of **black-box cells**
  that are not recognised as MOS (a PDK or in-house wrapper whose name matches
  no `device_type_rules` entry, so its pins are not `d`/`s`). Each item is
  `CELL:ROLE/ROLE[/ROLE…]`: `CELL` is a cell name or glob (case-insensitive),
  the roles are the cell's port names, or `1…n` when the ports are unknown
  (undefined cell). The listed pins of a device of that cell share one pin
  class, like MOS `d`/`s`: matching and the device comparison do not report
  swapped nets on them as a difference. Several items may name one cell
  (`nand2:a/b`, `nand2:c/d`); a role belongs to the first item that names it.
  Items are written `netlist.pin_swap = ["PULLMOS:1/3"]` in a config file,
  `--set netlist.pin_swap=PULLMOS:1/3` (comma-separated) or one per line in
  *Settings*. MOS devices need no option: `d`/`s` are always permutable.

## Parasitic elements

- **REQ-PAR-035** An `R`, `C` or `L` element is **parasitic** when any of:
  - it is inside a DSPF `*|NET` section;
  - it was read from a file whose header banner identifies an extraction tool
    (Calibre, StarRC, Quantus, or Magic's `NGSPICE file created from <cell>.ext`)
    and it has no model;
  - one of its nodes is a sub-node (contains the DSPF delimiter, or matches
    `subnode_pattern`, default `^(.+?)(?:[:#]|\.n)(\d+)$`, which covers DSPF-style
    `BL:3`, `BL#3` and Magic's `A.n2`);
  - its name matches `parasitic_name_patterns` (defaults: `^[rc]_par`,
    `^[rc]_\d+$`, case-insensitive) and it has no model.
- An element **has no model** when, after its nodes, it has at most one
  positional token and that token is a number or a quoted or braced
  expression (a named value parameter `r=`, `c=`, `l=`, `value=` also
  counts as a value), and no CDL `$[model]`; a Spectre element has no model
  when its master is the `resistor`, `capacitor` or `inductor` primitive.
  This is decided in the chunk, before models are known: an element whose
  token may be a model is never parasitic by the banner or name rules.
- The default name patterns do not include `^[rc]_?\d+$`, `^rr\d+$` or
  `^cc\d+$`: they match designed elements of schematics (`R1`, and `RR0`,
  `CC0` written by CDL netlisters). Extraction outputs are recognised by
  their banner, their sub-nodes or their DSPF sections.
- All rules are configurable (`--set netlist.subnode_pattern=…`,
  `netlist.parasitic_name_patterns=…`); the side summary reports how many
  elements were classified as parasitic and by which rule (M5).
