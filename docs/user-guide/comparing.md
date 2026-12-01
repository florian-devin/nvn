# Comparison options

## Presets

A preset sets the options for a kind of comparison. The built-in presets:

| Preset | Use |
| --- | --- |
| Schematic vs post-layout *(default)* | A schematic against its extraction: names ignored, parallel devices merged, small capacitors dropped, 0.5 % tolerance. |
| Schematic vs schematic | Two revisions of a schematic: names used, nothing merged, exact values. |
| Post-layout vs post-layout | Two extractions: like the default, 1 % tolerance, 2 % on capacitance. |
| Cross-simulator | The same circuit in two dialects: names used, 0.01 % tolerance. |

`nvn presets list` lists the built-in and your own presets; `nvn presets
show NAME` prints every option a preset sets. *Save as preset* in the
interface writes your current options as a preset of your own.

## Matching

Devices and nets are paired by connectivity, starting from **anchors**:

- `net_names = "ports"` (default): ports of the top cell and global nets with
  equal names are anchors; everything else is matched by topology.
- `net_names = "exact"`: every net whose name exists on both sides is an
  anchor (fast, for schematic-to-schematic).
- `net_names = "auto"`: no name anchors at all.
- `net_map = { VDDA = "VDD" }` pairs nets whose names differ.
- `ignore_instance_names = false` also anchors devices by name.

Each pair records how it was made (*anchor*, *topology*, *tie-break*,
*partial*, *vote*). Symmetric structures (bit slices) need tie-breaks; a
warning says how many pairs depend on them.

## Hierarchy

By default both sides are flattened (`hierarchy = "flatten"`). With
`hierarchy = "per_subckt"`, each subcircuit of A is compared with the
subcircuit of B of the same name (or `cell_map`), once, instead of every
instance.

## Reduction

Before matching, both sides are reduced so that equivalent circuits look
alike:

| Option | Default | Effect |
| --- | --- | --- |
| `parasitic_resistors` | `fold` | Fold parasitic resistor networks into their nets (`keep` keeps them as devices). |
| `merge_parallel_mos` | `true` | Merge parallel transistors (fingers) into one device with summed width. |
| `merge_caps` | `true` | Merge parallel designed capacitors. |
| `merge_series_r`, `merge_parallel_r` | `false` | Merge series or parallel designed resistors. |
| `drop_shorted_devices` | `true` | Drop devices whose pins are all on one net. |
| `min_cap` | `0` (`0.01f` in the default preset) | Ignore parasitic capacitors below this value. |
| `exclude_sources` | `true` | Leave voltage and current sources out. |

## Parameters and tolerance

A parameter differs when its relative difference exceeds `tolerance`
(`0.5%` by default). Per-parameter tolerances (`tolerance_per_param = { w =
"1%" }`), absolute tolerances (`abs_tolerance_per_param = { l = "1n" }`),
ignored parameters (`ignore_params = ["ad", "as"]`) and aliases
(`param_aliases = { mos = { wf = "w" } }`) refine this. Changing the
tolerance or the compared parameters in the interface reclassifies the
result at once, without comparing again.

## Scope

`--scope QUERY` (or `exclude = [...]` in a file) leaves out what a query
matches before the comparison, for example `--scope 'cell:decap*'` or
`--scope 'type:res model:rm*'`.

Every option and its default is listed in [configuration](configuration.md).
