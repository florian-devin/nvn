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
| `K` | mutual inductance | — (two or more `L` names, [compared](../comparison/matching.md#mutual-inductances)) | — | coupling | `mutual` |
| `D` | diode | 2 | model | area, then perimeter | `diode` |
| `Q` | BJT | 3–4 | model | area | `bjt` |
| `J` | JFET | 3 | model | area | `jfet` |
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
- **REQ-PAR-039** The model of an `S`, `W`, `O`, `T`, `U` or `Z` element MUST
  be its master, not a node: the last word when a model of that name is
  known, else the word after the usual number of nodes (4 for `S`, `O`, `T`;
  3 for `W` and `Z`). A word after the model is the initial state of the
  switch (`on`, `off`, parameter `state`) or the area of a MESFET. HSPICE
  `S` and `W` elements that name their model by a parameter (`mname=`,
  `RLGCmodel=`…) only have nodes.
- Because models and parameters may be defined after the element or in
  another file, this decision is taken once every file of the side is
  merged ([chunked parsing](chunked-parsing.md#phase-4--merge-ordered)).
- **REQ-PAR-041** A number after the model of a `D`, `Q` or `J` element is
  the area (parameter `area`), and a second one on a `D` is the perimeter
  (parameter `pj`): `D1 a k ndio 1p 4u` is `D1 a k ndio area=1p pj=4u`. The
  nodes and the model come first even when they look like numbers
  (`D1 1 2 1n4148`).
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
  match = '(?i)(^|[_.])n[ulhseimgx]{0,3}(mosfet|mos|fet|ch|lvt|svt|hvt|rvt)([0-9][a-z0-9]*|[a-z]{1,2}[0-9]*)?([_.]|$)|^n([_.0-9]|$)'
  kind  = "nmos"
  [[device_type_rules]]
  match = '(?i)(^|[_.])p[ulhseimgx]{0,3}(mosfet|mos|fet|ch|lvt|svt|hvt|rvt)([0-9][a-z0-9]*|[a-z]{1,2}[0-9]*)?([_.]|$)|^p([_.0-9]|$)'
  kind  = "pmos"
  ```

  A name is cut into words at `_` and `.`. A word is a transistor when it
  is a polarity letter (`n`, `p`), up to three flavour letters
  (`u l h s e i m g x`: `ull` is ultra-low-leakage), a keyword (`mos`,
  `mosfet`, `fet`, `ch`, or a threshold flavour `lvt svt hvt rvt`) and an
  optional suffix (digits, or one or two letters). The word may be anywhere
  in the name; the short names `n` and `p`, with an optional number, only at
  the start. This detects `nmos`, `nch_svt`, `nlvt`, `NUHVT`, `PUHVT`,
  `NULLMOS`, `NLLMOS4`, `PLLMOS4`, `PULLMOS`, `cmos090a_puhvt`, `NULLMOSPG`,
  `NULLMOSPD`, `PULLMOSPU`, `sky130_fd_pr__nfet_01v8`, `sg13_lv_nmos`,
  `p18`, and not cell names such as `nand2`, `nor2`, `ndio`, `pwell_tap`,
  `pad_io`, `pvt_corner`, `pmoscap` (a suffix has at most two letters).
  A word that names a logic gate or a sequential cell makes a name that
  also looks like a transistor **ambiguous** (see below): `inv`, `buf`,
  `nand`, `nor`, `and`, `or`, `xor`, `xnor`, `mux`, `aoi`, `oai`, `tgate`,
  `dff`, each optionally followed by a number with up to two letters
  before it (`nand2`, `nor3x1`, `invx4`, `2b`) or by one or two variant
  letters among `r s n b x z` (`dffr`, `dffrs`); and `ao`, `oa` followed by
  a number (`ao21`, `oa22`). So `inv_nlvt_buf`, `nch_nand2` and
  `dffr_nlvt` are ambiguous, while `nmos_inverter`, `nch_ore` and
  `nch_hv_oa` are transistors (`inverter`, `ore`, `oa` are not gate
  words). This check is the first built-in rule: names the user lists in
  `nmos_cells` or `pmos_cells` are transistors, and names in
  `not_mos_cells` (REQ-PAR-038) are not, without ambiguity.

  For an `M` element with no matching rule the kind is `mos` (polarity
  unknown) and `PAR-W-UNKNOWN-POLARITY` is raised. An `M` element is a MOS
  by its prefix, so an ambiguous model name gives its polarity.

### Ambiguous names

A name such as `inv_nlvt_buf` may be a cell or an in-house transistor.
Test PDKs cannot cover every private naming scheme, so the context
decides, once per side after every file is merged, then across the two
sides of a comparison:

- **A defined cell with a body** is a cell: it is flattened, and its
  content tells what it is (OpenRAM writes one-transistor cells such as
  `inv_nmos11`; flattening keeps the geometry of the transistor inside).
- **A name without definition** (or with an empty definition) is a
  transistor of the kind its name gives when certain transistors are more
  than half of the *active devices* of the design, and every instance of
  the name has 3 to 6 nodes; otherwise it is a black box. Active devices
  are `M` elements, instances of transistor names (wrappers and names
  without definition), `D`, `Q` and `J` elements, instances of cells kept
  as black boxes, and the ambiguous instances themselves; passive
  elements and sources are not. A transistor-level netlist is made mostly
  of transistors, a netlist of standard cells is not.
- Devices are counted **per instance** in the design: the elements written
  at the top level of the netlist when there are any, else the subcircuit
  that no other instantiates and holds the most active devices (ties: the
  first in source order). The devices of a defined cell count once per
  instance of it, so a cell library included but not used (thousands of
  `M` lines in cells the design never instantiates) does not count, and a
  transistor-level cell used many times counts many times. A cell that
  instantiates itself counts once (`ELAB-E-RECURSION` reports it at
  elaboration). Counts saturate at 2⁶⁴−1.
- Each ambiguous name without definition raises one
  `PAR-W-AMBIGUOUS-NAME`, at its first instance, with the decision and the
  counts; `nmos_cells`, `pmos_cells` or `not_mos_cells` decide instead.
  The parsed netlist records the decisions (`ambiguous_names` in
  `nvn parse --json`).
- Elements are counted in parallel over fixed shards and the counts are
  summed, so the decision does not depend on the number of workers
  (REQ-GEN-038).
- **Both sides of a comparison read a name the same way.** A cell-level
  schematic and a transistor-level extraction may decide differently;
  their devices would then never pair. When one side reads an ambiguous
  name as a transistor and the other as a cell, both read it as the
  transistor (the black boxes of that name become transistors at
  elaboration), with `CMP-W-AMBIGUOUS-NAME`. `not_mos_cells` on both sides
  makes it a cell on both.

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
  - its name matches `blackbox_cells` (user globs); a definition nested in
    another cell also matches by its path (`outer.inner`), to choose one of
    several cells of the same name;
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
| `res`, `cap`, `ind` | `p n` (+ `sub`) | `{p, n}` |
| `diode` | `a k` (+ `sub`) | — |
| `mutual` | `l1 l2 …`, the inductors coupled | all |
| `bjt` | `c b e` (+ `s`) | — |
| `jfet` | `d g s` | `{d, s}` |
| `vsrc`, `isrc` | `p n` | — |
| `ctrl` | `p n cp cn` | — |
| `blackbox`, subckt instance | port names of the cell (or `1…n`) | from the `pin_swap` option, e.g. `MYCELL:1/3` |
| `other` | `1…n` | — |

- **REQ-PAR-034** A 3-terminal MOS gets an implicit bulk role `b` connected to
  a placeholder net `<unconnected>`; the difference to a 4-terminal device is
  reported as a pin difference, not as a different device kind.

- **REQ-PAR-038** The user controls name-based detection with three lists of
  case-insensitive glob patterns on the whole name (`*`, `?`, `[…]`), options
  `netlist.not_mos_cells`, `netlist.nmos_cells` and `netlist.pmos_cells`
  (also per side as `netlist.a.…`, `netlist.b.…`), edited in *Settings* one
  pattern per line:
  - `nmos_cells`, `pmos_cells`: names to treat as NMOS or PMOS, in addition
    to the built-in rules (for example `NULLMOS*`, `my_pdk_n*`);
  - `not_mos_cells`: names that are **not** transistors, even when a rule
    or one of the two lists matches. A defined cell of that name is then
    flattened like any subcircuit (or is a black box when undefined or
    empty); a model of that name on an `M` element has an unknown polarity
    (`PAR-W-UNKNOWN-POLARITY`).

  Order: `not_mos_cells`, then `nmos_cells`, then `pmos_cells`, then the
  built-in `device_type_rules`. The lists only act where the kind comes from
  a name (cells and models without a definition, PDK wrappers, macro-models);
  a model defined with a type (`.model x nmos`) keeps that type.
- **REQ-PAR-037** `pin_swap` declares permutable pins of **black-box cells**
  that are not recognised as MOS (a PDK or in-house wrapper whose name matches
  no `device_type_rules` entry, so its pins are not `d`/`s`). Each item is
  `CELL:ROLE/ROLE[/ROLE…]`: `CELL` is a cell name or glob (case-insensitive),
  the roles are the cell's port names, or `1…n` when the ports are unknown
  (undefined cell). The listed pins of a device of that cell share one pin
  class, like MOS `d`/`s`: matching and the device comparison do not report
  swapped nets on them as a difference. Several items may name one cell
  (`nand2:a/b`, `nand2:c/d`); a role belongs to the first item that names it.
  Items are written `netlist.pin_swap = ["MYCELL:1/3"]` in a config file,
  `--set netlist.pin_swap=MYCELL:1/3` (comma-separated) or one per line in
  *Settings*. MOS devices need no option: `d`/`s` are always permutable.
  Each item has a pin class of its own: `CELL:a/b` and `CELL:a/c` make
  `a`, `b` swappable, and not `c` with them (`a` belongs to the first
  item). In a comparison both sides use the union of their items (A's
  first), so an item given for one side only (`netlist.a.pin_swap`) still
  applies to the pins of both; elaborating one side alone (side summary,
  capacitance re-scan) uses that side's items, as pin classes only matter
  to matching. An item that names a cell but gives its class to fewer than
  two pins of a device (its roles are not pins of the cell, or an earlier
  item claimed them) does nothing and raises `ELAB-W-PIN-SWAP` once per
  item and cell, on the side that declared the item (for example
  `MYCELL:1/3` on a defined cell, whose pins are its port names).

## Parasitic elements

- **REQ-PAR-035** An `R`, `C` or `L` element is **parasitic** when any of:
  - it is inside a DSPF `*|NET` section;
  - it was read from a file whose header banner identifies an extraction tool
    (Calibre, StarRC, Quantus, or Magic's `NGSPICE file created from <cell>.ext`)
    and it has no model;
  - one of its nodes is a sub-node (contains the DSPF delimiter, or matches
    `subnode_pattern`, default `^(.+?)[:#](\d+)$`, which covers DSPF-style
    `BL:3` and `BL#3`). With the default pattern, `A.n2` is a sub-node too in
    a file whose banner is Magic's, and only there: elsewhere it is the net
    `n2` of the instance `A` of a flattened netlist;
  - its name matches `parasitic_name_patterns` (defaults: `^[rc]_par`,
    `^[rc]_\d+$`, case-insensitive) and it has no model.
- In a DSPF file the **section** decides alone: an `R`, `C` or `L` element is
  parasitic inside a `*|NET` section and designed in the
  [instance section](dialects/dspf.md#instance-section), whatever its name
  and its nodes.
- An element with a model and geometry but no value is designed.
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
