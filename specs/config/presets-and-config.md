# Presets and configuration

> Status: Draft
> Related: [ADR-0006](../adr/0006-toml-configuration.md), [CLI](../cli/nvn-command.md), [settings](../ui/screens/settings.md)

## Files and locations

| File | Location | Content |
| --- | --- | --- |
| User config | `$XDG_CONFIG_HOME/nvn/config.toml` (default `~/.config/nvn/config.toml`) | Defaults, include paths, netlist rules, saved filters. |
| User presets | `$XDG_CONFIG_HOME/nvn/presets/<name>.toml` | One preset per file. |
| State | `$XDG_STATE_HOME/nvn/state.toml` (default `~/.local/state/nvn/`) | Recent paths, last preset, window preferences. |
| Project options | `./nvn.toml` (if present) or `--options FILE` | Options for a design directory, typically committed with it and used in CI. |
| Waivers | `--waivers FILE`, chosen in the UI, or by default `~/.local/nvn/waivers/<A stem>-vs-<B stem>.toml` | See [waivers](../comparison/waivers.md#ui). |

- **REQ-CFG-001** Effective options are computed in this order, each layer
  overriding the previous: built-in defaults → user config → selected preset →
  project options file → command-line flags and `--set` → changes made in the
  UI during the session. The UI shows which layer set each modified option
  (tooltip).
- When `./nvn.toml` is used, nvn prints `Using options from ./nvn.toml`.
- **REQ-CFG-002** Unknown keys produce a warning (forward compatibility);
  invalid values produce an error with `file:line` and the expected type.
- Every file has `version = 1`.

### File structure

| Part | User config | Preset | Options file |
| --- | --- | --- | --- |
| [General settings](#general-settings) | top level | — | — |
| `name`, `description`, `base` | — | top level | — |
| `preset` (the preset to start from) | — | — | top level |
| [Comparison options](#comparison-options) | `[options]` | `[options]` | `[options]` |
| [Netlist reading options](#netlist-reading-options) | `[netlist]`, `[netlist.a]`, `[netlist.b]` | same | same |
| Saved filters | `[[saved_filter]]` (`view`, default `devices`; `name`; `query`) | — | — |

- Values are written with their TOML type or as the text of
  `--set KEY=VALUE`: `tolerance = "1%"` and `tolerance = 0.01` are
  equivalent, as are `min_cap = "0.01f"` and `min_cap = 1e-17`. Lists are
  arrays, maps are tables (`net_map = { VDDA = "VDD" }`; per kind:
  `param_aliases = { mos = { wf = "w" } }`), `shorts` is an array of pairs
  and `ignore_params_for` an array of `{ model, params }` tables.
  `[netlist]` also takes `top`, `dialect`, `include_paths`, `defines` (a
  table) and `recursive`.
- The preset is chosen by `--preset`, else the options file's `preset`,
  else `default_preset`. A preset without `base` starts from the default
  built-in preset. `--preset` also takes a preset file path (a value with
  `/` or ending in `.toml`). User presets are found by `name`
  (case-insensitive), which defaults to the file stem; a user preset
  cannot take the name of a built-in preset, and a broken preset file is
  reported and skipped.
- The settings of the user config come **before** the built-in preset:
  the preset overrides the options it sets (see the table below), and the
  user config's other options stay.
- List options of `[netlist]` (`include_paths`, `model_library_globs`,
  `blackbox_cells`, `pin_swap`, `nmos_cells`, `pmos_cells`, `not_mos_cells`, `parasitic_name_patterns`) written as TOML arrays
  keep their items whole, commas included (`'^r[0-9]{1,3}$'`); with
  `--set` they are comma-separated.
- `include_paths` and `defines` of every layer add up: include
  directories of the files come after those of the command line and
  `NVN_INCLUDE_PATH` ([REQ-INC-004](../input/includes-and-libraries.md#resolution-order));
  defines of the command line override those of the files.
- An invalid file is a usage error (exit code 2) naming `file:line`.

## General settings

| Key | Type | Default | Spec |
| --- | --- | --- | --- |
| `jobs` | integer | `0` (all allocated cores) | [parallelism](../architecture/parallelism-and-resources.md#cpu-allocation) |
| `memory_limit` | size or `auto` | `auto` | [parallelism](../architecture/parallelism-and-resources.md#memory-limit) |
| `default_preset` | string | `Schematic vs post-layout` | below |
| `idle_timeout` | duration | `15m` | [CLI](../cli/nvn-command.md#lifecycle) |
| `window` | `auto`, `always` or `never` | `auto` | [embedded window](../cli/embedded-window.md#choosing-how-the-ui-opens) |
| `window_timeout` | duration | `15s` | [embedded window](../cli/embedded-window.md#availability) |
| `page_size` | integer | `100` | [Devices view](../ui/screens/devices.md#table) |
| `hidden_builtin_filters` | list of `"view/name"` | `[]` | [saved filters](../filtering/overview.md#saved-filters) |

## Comparison options

| Key | Type | Default | Spec |
| --- | --- | --- | --- |
| `ignore_instance_names` | bool | `false` | [matching](../comparison/matching.md#anchors) |
| `net_names` | `exact` \| `ports` \| `auto` | `exact` | [matching](../comparison/matching.md#anchors) |
| `hierarchy` | `flatten` \| `per_subckt` | `flatten` | [hierarchy](../comparison/hierarchy.md) |
| `match_model` | bool | `true` | [matching](../comparison/matching.md#graph-model) |
| `net_map`, `model_map`, `cell_map` | table | `{}` | [matching](../comparison/matching.md), [normalisation](../comparison/normalization.md#models), [hierarchy](../comparison/hierarchy.md) |
| `device_map` | list of `[A path, B path]` pairs | `[]` | [matching](../comparison/matching.md#manual-device-pairs); with `--set`: `device_map=MN12=XI3.M0,MN13=XI3.M1` |
| `partial_match_threshold` | float | `0.5` | [matching](../comparison/matching.md) |
| `name_case` | `auto` \| `sensitive` \| `insensitive` | `auto` | [normalisation](../comparison/normalization.md#names) |
| `path_separators` | list | `[".", "/"]` | normalisation |
| `normalize_busbits`, `strip_bang` | bool | `true` | normalisation |
| `merge_ground_aliases` | bool | `true` | [normalisation](../comparison/normalization.md#nets) |
| `ground_aliases` | list | `["0", "gnd", "gnd!"]` | normalisation |
| `shorts` | list of pairs | `[]` | normalisation |
| `param_aliases` | table per kind | `{}` | [normalisation](../comparison/normalization.md#parameters) |
| `param_defaults` | table per kind | `{ mos = { m = 1, nf = 1 } }` | normalisation |
| `mos_width_convention` | `total` \| `per_finger` (+ per-model overrides in `per_finger_models`, a list of model globs) | `total` | [normalisation](../comparison/normalization.md#effective-mos-size) |
| `apply_scale` | bool | `true` | [values](../parsing/values-units-expressions.md#geometry-scaling) |
| `parasitic_resistors` | `fold` \| `keep` | `fold` | [reduction](../comparison/reduction.md) |
| `min_cap` | value | `0` | [capacitance](../comparison/capacitance.md#small-net-pairs) |
| `drop_shorted_devices` | bool | `true` | reduction |
| `merge_caps` | bool | `true` | reduction |
| `merge_series_r`, `merge_parallel_r` | bool | `false` | reduction |
| `merge_parallel_mos` | bool | `true` | reduction |
| `merge_series_mos` | bool | `false` | [reduction](../comparison/reduction.md#8-merge-series-mos-stacks) |
| `exclude_sources` | bool | `true` | [pipeline](../comparison/pipeline.md) |
| `tolerance` | percentage | `0.5%` | [parameter diff](../comparison/parameter-diff.md) |
| `tolerance_per_param`, `abs_tolerance_per_param` | table | `{}` | parameter diff |
| `ignore_params` | list | `[]` | parameter diff |
| `compare_params` | list (empty = all) | `[]` | parameter diff |
| `ignore_params_for` | list of `{model, params}` | `[]` | parameter diff |
| `cap_tolerance` | percentage, or `same` (follows `tolerance`) | `same` | [capacitance](../comparison/capacitance.md) |
| `cap_abs_tolerance` | value | `0.01f` | capacitance |
| `res_tolerance` | percentage, or `same` (follows `tolerance`) | `same` | [resistance](../comparison/resistance.md#comparison) |
| `res_abs_tolerance` | value | `1` | resistance |
| `cap_ground_names` | list | `["0", "gnd", "gnd!", "vss", "vss!"]` | capacitance |
| `top_contributors` | integer | `16` | [capacitance](../comparison/capacitance.md#aggregation-per-side) |
| `exclude` | list of queries | `[]` | [filtering](../filtering/overview.md#scope-filters) |
| `compare_mode` | `auto` \| `netlists` \| `libraries` | `auto` | [model libraries](../comparison/model-libraries.md#choosing-the-mode) |
| `sections` | list (empty = all) | `[]` | [model libraries](../comparison/model-libraries.md#reading-a-library-side) |
| `section_map` | table | `{}` | [model libraries](../comparison/model-libraries.md#pairing-sections) |
| `bin_range_params` | list | `["lmin", "lmax", "wmin", "wmax", "nfinmin", "nfinmax", "nfmin", "nfmax"]` | [model libraries](../comparison/model-libraries.md#bins) |
| `compare_section_params` | bool | `true` | [model libraries](../comparison/model-libraries.md#section-parameters) |
| `model_param_defaults` | list of `{model, params}` | `[]` | [model libraries](../comparison/model-libraries.md#pairing-and-diffing-models) |
| `model_cards` | `ignore` \| `flag` \| `mismatch` | `flag` | [model libraries](../comparison/model-libraries.md#model-cards-in-netlist-comparisons) (netlist mode) |
| `compare_settings` | bool | `true` | [options and parameters](../comparison/options-and-parameters.md#pairing) (netlist mode) |
| `option_map` | table | `{}` | [options and parameters](../comparison/options-and-parameters.md#pairing) |
| `compare_library_params` | bool | `false` | [options and parameters](../comparison/options-and-parameters.md#pairing) |
| `ignore_options`, `ignore_global_params` | list of globs | `[]` | [options and parameters](../comparison/options-and-parameters.md#statuses) |

## Netlist reading options

Under `[netlist]`, with optional per-side overrides in `[netlist.a]` and
`[netlist.b]`:

| Key | Default | Spec |
| --- | --- | --- |
| `dialect` | `auto` | [format detection](../input/format-detection.md) |
| `top` | automatic | [hierarchy](../comparison/hierarchy.md#top-cell-selection) |
| `include_paths` | `[]` | [includes](../input/includes-and-libraries.md#resolution-order) |
| `recursive` | `false` | [sources](../input/sources.md#folders) |
| `defines` | `{}` | [values](../parsing/values-units-expressions.md#parameters-and-scopes) |
| `title_line` | `auto` | [lexical rules](../parsing/lexical-rules.md#title-line) |
| `include_once` | `true` | includes |
| `max_include_depth` | `64` | includes |
| `model_libraries` | `declarations` | [includes](../input/includes-and-libraries.md#model-libraries) |
| `model_library_globs` | `[]` | includes |
| `duplicate_subckt` | `last` | [sources](../input/sources.md#several-entry-files-on-one-side) |
| `blackbox_cells` | `[]` | [device classification](../parsing/device-classification.md#macro-models-and-black-boxes) |
| `pin_swap` | `[]` | [device classification](../parsing/device-classification.md#pin-roles-and-permutability) (`CELL:ROLE/ROLE` items) |
| `device_type_rules` | built-in list (not configurable yet) | [device classification](../parsing/device-classification.md#macro-models-and-black-boxes) |
| `nmos_cells`, `pmos_cells`, `not_mos_cells` | `[]` | device classification (REQ-PAR-038): names declared as NMOS, as PMOS, or never a MOS |
| `parasitic_name_patterns`, `subnode_pattern` | built-in | [device classification](../parsing/device-classification.md#parasitic-elements) |
| `cdl_bang_is_global` | `true` | [CDL](../parsing/dialects/cdl.md) |
| `scale` | none (from the netlist) | [values](../parsing/values-units-expressions.md#geometry-scaling) |

## Built-in presets

| Option | Schematic vs post-layout *(default)* | Schematic vs schematic | Post-layout vs post-layout | Cross-simulator |
| --- | --- | --- | --- | --- |
| `net_names` | `exact` | `exact` | `exact` | `exact` |
| `ignore_instance_names` | `false` | `false` | `false` | `false` |
| `parasitic_resistors` | `fold` | `fold` | `fold` | `fold` |
| `merge_caps` | `true` | `false` | `true` | `false` |
| `merge_parallel_mos` | `true` | `false` | `true` | `false` |
| `min_cap` | `0.01f` | `0` | `0.01f` | `0` |
| `tolerance` | `0.5%` | `0` | `1%` | `0.01%` |
| `cap_tolerance` | `0.5%` | `same` | `2%` | `same` |
| `ignore_params` | `ad as pd ps nrd nrs sa sb sd` | `[]` | `ad as pd ps nrd nrs sa sb sd` | `[]` |
| `ignore_options` | `post probe list node ingold numdgt measform search` | `[]` | `[]` | `[]` |

Built-in presets cannot be modified; *Save as preset* creates a user preset.

## Example files

```toml
# ~/.config/nvn/presets/sram-pex.toml
version = 1
name = "SRAM PEX review"
description = "Schematic vs Calibre PEX for SRAM macros"
base = "Schematic vs post-layout"

[options]
tolerance = "1%"
ignore_params = ["ad", "as", "pd", "ps", "sa", "sb"]
exclude = ["cell:decap*"]
net_map = { "VDDA" = "VDD" }
```

```toml
# ~/.config/nvn/config.toml
version = 1
default_preset = "SRAM PEX review"
jobs = 0                # use every core allocated to the LSF job
idle_timeout = "15m"
page_size = 100

[netlist]
include_paths = ["/pdk/n7/models"]
model_library_globs = ["/pdk/**"]

[[saved_filter]]
view = "devices"
name = "Big W changes"
query = "changed:w delta.w>10%"
```

## Implementation notes (M7)

- `internal/toml` decodes TOML 1.0 with line numbers (no dependency);
  `internal/config` reads the three file kinds and applies the layers.
- `nvn presets list` lists the built-in and user presets, marking the
  default; `nvn presets show NAME` prints a preset with every comparison
  option it results in, as a preset file.
- The UI's *Preset* select lists the user presets (each applied on top of
  the user config). The preset chosen on the command line keeps the
  options of the options file and of `--set` in the UI.
- *Save as preset* (UI, `PUT /api/v1/presets/{name}`) writes
  `presets/<name>.toml` (lower case, other characters than letters,
  digits, `-` and `_` become `-`) with `base` set to the built-in preset
  the current preset is based on, and under `[options]` every comparison
  option that differs from that base, with its TOML type. The options
  then include the user config and the options file as seen in the UI;
  netlist options are not saved. An existing preset keeps its file when
  it is replaced.
- Every option control of the Load screen has a tooltip naming the
  layer that set its value: the initial layer (preset, user config,
  options file with `file:line`, command line or built-in default) while
  the value is unchanged, the selected preset when the value is the
  preset's, else "Changed in the UI" (`GET /session` gives
  `option_origins`). This includes the controls of the *Advanced* section.
- The Settings dialog edits `default_preset`, `page_size`,
  `idle_timeout`, saved filters and user presets
  ([settings](../ui/screens/settings.md#implementation-notes-m7)).
- The state file holds `last_preset` and `recent_paths` (20 at most,
  newest first). nvn rewrites it in the background after each load and
  comparison; an invalid file is reported and ignored. The interactive
  mode starts from `last_preset` when no layer chooses a preset (no
  `--preset`, options file `preset` or `default_preset`) and the preset
  still exists; `nvn compare` never reads the state, so that batch runs
  do not depend on the UI. Window preferences are not stored yet.
