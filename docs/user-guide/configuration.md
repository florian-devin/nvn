# Configuration

## Files

| File | Location | Content |
| --- | --- | --- |
| User config | `~/.config/nvn/config.toml` (`$XDG_CONFIG_HOME`) | Your defaults, include paths, saved filters. |
| User presets | `~/.config/nvn/presets/NAME.toml` | One preset per file. |
| Project options | `./nvn.toml`, or `--options FILE` | Options for a design directory, committed with it. |
| Waivers | `--waivers FILE` | See [waivers](results.md). |
| State | `~/.local/state/nvn/state.toml` | Recent paths and the last preset. |

*Settings* in the interface edits the user config in place, keeping your
comments.

## Order of precedence

Options are applied in this order, each layer overriding the previous:
built-in defaults → user config → preset → project options file →
command line (`--set`, `-I`, …) → changes made in the interface. In the
interface, hovering a changed option shows which layer set it.

## Examples

```toml
# ~/.config/nvn/config.toml
version = 1
default_preset = "SRAM PEX review"
jobs = 0                # every core allocated to the job
idle_timeout = "15m"

[netlist]
include_paths = ["/pdk/n7/models"]

[[saved_filter]]
view = "devices"
name = "Big W changes"
query = "changed:w delta.w>10%"
```

```toml
# ~/.config/nvn/presets/sram-pex.toml
version = 1
name = "SRAM PEX review"
base = "Schematic vs post-layout"

[options]
tolerance = "1%"
ignore_params = ["ad", "as", "pd", "ps", "sa", "sb"]
exclude = ["cell:decap*"]
net_map = { VDDA = "VDD" }
```

```toml
# ./nvn.toml, next to the design
version = 1
preset = "Schematic vs post-layout"

[options]
cap_tolerance = "2%"

[netlist.b]
dialect = "dspf"
```

Every value can also be given on the command line as `--set KEY=VALUE`, for
example `--set tolerance=1%` or `--set netlist.b.dialect=dspf`. Unknown keys
give a warning; invalid values give an error with the file and line.

## Comparison options

In the interface, every option below has a control: the usual ones in the
*Comparison options* card, the others by domain in its *Advanced* section,
which also takes `KEY = VALUE` lines.

| Key | Default |
| --- | --- |
| `net_names` | `exact` (`ports`, `auto`) |
| `ignore_instance_names` | `false` |
| `hierarchy` | `flatten` (`per_subckt`) |
| `match_model` | `true` |
| `net_map`, `model_map`, `cell_map` | `{}` |
| `device_map` | `[]` (pairs of device paths, A then B) |
| `name_case` | `auto` (`sensitive`, `insensitive`) |
| `merge_ground_aliases`, `ground_aliases` | `true`, `["0", "gnd", "gnd!"]` |
| `parasitic_resistors` | `fold` (`keep`) |
| `min_cap` | `0` |
| `merge_parallel_mos`, `merge_caps` | `true` |
| `merge_series_r`, `merge_parallel_r` | `false` |
| `merge_series_mos` | `false` |
| `drop_shorted_devices`, `exclude_sources` | `true` |
| `mos_width_convention` | `total` (`per_finger`) |
| `tolerance` | `0.5%` |
| `tolerance_per_param`, `abs_tolerance_per_param` | `{}` |
| `ignore_params`, `compare_params` | `[]` |
| `cap_tolerance`, `cap_abs_tolerance` | `same` (follows `tolerance`), `0.01f` |
| `res_tolerance`, `res_abs_tolerance` | `same` (follows `tolerance`), `1` |
| `top_contributors` | `16` |
| `exclude` | `[]` |

## General settings

`jobs` (0 = all allocated cores), `memory_limit` (`auto`), `default_preset`,
`idle_timeout` (`15m`), `page_size` (`100`).
