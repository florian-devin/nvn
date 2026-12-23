# Comparison options

## Presets

A preset sets the options for a kind of comparison. The built-in presets:

| Preset | Use |
| --- | --- |
| Schematic vs post-layout *(default)* | A schematic against its extraction: parallel devices merged, small capacitors dropped, 0.5 % tolerance. |
| Schematic vs schematic | Two revisions of a schematic: names used, nothing merged, exact values. |
| Post-layout vs post-layout | Two extractions: like the default, 1 % tolerance, 2 % on capacitance. |
| Cross-simulator | The same circuit in two dialects: names used, 0.01 % tolerance. |

`nvn presets list` lists the built-in and your own presets; `nvn presets
show NAME` prints every option a preset sets. *Save as preset* in the
interface writes your current options as a preset of your own.

## Matching

Devices and nets are paired by connectivity, starting from **anchors**:

- `net_names = "ports"`: ports of the top cell and global nets with
  equal names are anchors; everything else is matched by topology.
- `net_names = "exact"` (default): every net whose name exists on both sides is an
  anchor (fast, for schematic-to-schematic).
- `net_names = "auto"`: no name anchors at all.
- `net_map = { VDDA = "VDD" }` pairs nets whose names differ.
- `ignore_instance_names = false` (default) also anchors devices of equal
  names; `true` pairs devices by connectivity only. Use `true` with
  `net_names = "ports"` when the names of one side mean nothing, such as a
  renumbered extraction.
- `device_map = [["MN12", "XI3.M0"]]` pairs two devices by hand (see
  [Pairing devices by hand](results.md#pairing-devices-by-hand)).

Each pair records how it was made (*anchor*, *topology*, *tie-break*,
*partial*, *vote*, *manual*). Symmetric structures (bit slices) need tie-breaks; a
warning says how many pairs depend on them.

## Hierarchy

By default both sides are flattened (`hierarchy = "flatten"`). With
`hierarchy = "per_subckt"`, each subcircuit of A is compared with the
subcircuit of B of the same name (or `cell_map`), once, instead of every
instance. A subcircuit defined inside another one is compared too, under
the name `outer.inner`.

### Files without a top cell

When a file or folder defines several subcircuits that nothing
instantiates — a cell library, or flat cells extracted one by one — and
none is named like the file, the side has **no top cell**. nvn then
compares every subcircuit with the subcircuit of the same name on the
other side (each one once, its child instances as black boxes, like
`hierarchy = "per_subckt"`), whatever the hierarchy option says:

```bash
nvn compare lib_rev1.sp lib_rev2.sp
```

Cells defined on one side only are reported `a-only` or `b-only`;
`cell_map` pairs cells whose names differ. The *Subcircuits* tab lists
one row per cell. To compare one cell only, choose it as the top cell
(`--top-a`, `--top-b`, or the *Top cell* selector of the Load screen).

## Reduction

Before matching, both sides are reduced so that equivalent circuits look
alike:

| Option | Default | Effect |
| --- | --- | --- |
| `parasitic_resistors` | `fold` | Fold parasitic resistor networks into their nets (`keep` keeps them as devices). |
| `merge_parallel_mos` | `true` | Merge parallel transistors (fingers) into one device with summed width. |
| `merge_caps` | `true` | Merge parallel designed capacitors. |
| `merge_series_r`, `merge_parallel_r` | `false` | Merge series or parallel designed resistors. |
| `merge_series_mos` | `false` | Merge a stack of series MOS devices sharing gate, bulk, model and W (joined by nets used by nothing else) into one device whose L is the sum: a schematic `l=0.4u` matches a layout stack of two `l=0.2u` devices. |
| `drop_shorted_devices` | `true` | Drop devices whose pins are all on one net. |
| `min_cap` | `0` (`0.01f` in the default preset) | Leave out the net pairs whose total capacitance is below this value on both sides. |
| `exclude_sources` | `true` | Leave voltage and current sources out. |

## Drain and source swapped

Layout extraction often writes a transistor with drain and source the other
way round. nvn never reports that for MOS devices (`M…` elements and
recognised PDK wrappers): `d` and `s` are interchangeable, and so are the
two pins of resistors and capacitors. The parameters that follow the swap
(`ad`/`as`, `pd`/`ps`, …) are ignored by the layout presets.

A cell that nvn does not recognise as a transistor (its name matches no
device type rule) is a black box whose pins are not interchangeable, so a
swap shows as `≠ Nets`. Declare the pins that may be swapped with
`pin_swap`, as `CELL:ROLE/ROLE` (pins by port name, or by number when the
cell is not defined):

```bash
nvn compare --set netlist.pin_swap=MYCELL:1/3 schematic.cdl layout.spice
```

In a config file: `[netlist]` `pin_swap = ["MYCELL:1/3"]`. *Settings* edits
the same list, one rule per line. A rule given for one side applies to
both. Pins are numbered only for a cell without definition; a defined cell
names its pins by port name (`MYCELL:d/s`): `ELAB-W-PIN-SWAP` warns about a
rule that finds fewer than two pins.

## Which names are transistors

An `M` element is a transistor by its prefix. A cell or model without a
definition (`X1 … PULLMOS`), or a PDK wrapper subcircuit, is a transistor
when its name looks like one. nvn recognises `nmos`, `nch_svt`, `nlvt`,
`NUHVT`, `NULLMOS`, `NLLMOS4`, `PULLMOS`, `cmos090a_puhvt`, `NULLMOSPG`,
`sky130_fd_pr__nfet_01v8`… and not `nand2`, `nor2`, `ndio`, `pad_io`. A name
with a logic-gate word (`inv`, `buf`, `nand`, `nor`, `and`, `or`, `xor`,
`xnor`, `mux`, `aoi`, `oai`, `dff`…) is ambiguous: `inv_nlvt_buf`,
`nch_nand2`. A defined cell of that name is flattened. A name without
definition is read as a transistor when most active devices of the design,
counted per instance, are transistors (a transistor-level netlist), and as
a black box otherwise (a netlist of standard cells); nvn says which with
`PAR-W-AMBIGUOUS-NAME`. Cells the design does not use do not count. When
the two sides decide differently, both read the name as a transistor
(`CMP-W-AMBIGUOUS-NAME`).

Two kinds of correction, both in *Settings* (one name or glob pattern per
line, case-insensitive) or in a config file:

```toml
[netlist]
nmos_cells = ["MYN_*"]       # also NMOS
pmos_cells = ["MYP_*"]       # also PMOS
not_mos_cells = ["inv_nlvt_buf"]   # looks like a MOS but is a cell
```

`not_mos_cells` wins over everything else that is based on a name: the cell
is then flattened (or kept as a black box if it is not defined) like any
other.

## Parameters and tolerance

A parameter differs when its relative difference exceeds `tolerance`
(`0.5%` by default). Per-parameter tolerances (`tolerance_per_param = { w =
"1%" }`), absolute tolerances (`abs_tolerance_per_param = { l = "1n" }`),
ignored parameters (`ignore_params = ["ad", "as"]`) and aliases
(`param_aliases = { mos = { wf = "w" } }`) refine this. Changing the
tolerance or the compared parameters in the interface reclassifies the
result at once, without comparing again.

### Model cards

When both sides load the model cards of their devices (`.model`
statements written in the netlist, or model libraries read with
`netlist.model_libraries = full`), nvn also compares the card of each
paired device: for a binned family (`nch.1`, `nch.2`, …), the bin whose
L, W (total width), NFIN and NF range contains the device. A pair whose
cards differ gets a *card* marker in the Devices view and the differing
card parameters in the detail panel; query them with
`modelchanged:true status:identical,mismatch`. The status is unchanged
by default; `model_cards = "mismatch"` makes such a pair `mismatch`, and
`model_cards = "ignore"` turns the comparison off.

## Scope

`--scope QUERY` (or `exclude = [...]` in a file) leaves out what a query
matches before the comparison, for example `--scope 'cell:decap*'` or
`--scope 'type:res model:rm*'`.

Every option and its default is listed in [configuration](configuration.md).
