# Normalisation

> Status: Draft
> Related: [pipeline](pipeline.md), [IR names](../parsing/intermediate-representation.md#names),
> [values](../parsing/values-units-expressions.md)

Normalisation makes the two sides comparable without changing the circuit.
Original names and values are always kept for display.

## Names

| Rule | Default | Option |
| --- | --- | --- |
| Case | Case-insensitive if either side contains a case-insensitive dialect (SPICE family). A collision (`VSS` and `vss` distinct in Spectre) raises a warning. | `name_case = auto \| sensitive \| insensitive` |
| Hierarchy separator | `.` and `/` both map to `.` | `path_separators` |
| Bus bits | `x[3]`, `x<3>`, `x(3)` → `x<3>` | `normalize_busbits` (on) |
| Spectre escapes | `net\<0\>` → `net<0>` | — |
| CDL global marker | `vdd!` ≡ `vdd` | `strip_bang` (on) |

- `path_separators` applies to device paths and net names alike: every
  separator listed is read as `.` on both sides. A flat netlist that joins
  hierarchy levels with `_` (`XI289_XXM12`, net `XI289_out`) pairs by name
  with the flattened hierarchy of the other side (`XI289.XXM12`,
  `XI289.out`) once `_` is listed. Names that only differ by a separator
  on one side are not merged: they raise the name-collision warning. The
  Load screen edits the list as chips (*Hierarchy separators*).
- **REQ-CMP-010** Name normalisation MUST be applied identically on both sides
  and MUST NOT merge two nets of the same side unless a rule says so (shorts,
  ground aliases). Accidental merges caused by case folding are reported.

## Nets

1. **Globals** — nets declared global are the same net in every scope.
2. **Shorts** — `.connect` / `*.CONNECT` pairs and user `shorts` merge nets
   (union-find); all names become aliases.
3. **Ground aliases** — names in `ground_aliases` (default
   `["0", "gnd", "gnd!"]`) are merged into one ground net per side when
   `merge_ground_aliases` is on (default). Diagnostic `CMP-I-GROUND-ALIAS`
   lists what was merged. Adding `vss` to the list is a preset choice.

## Parameters

- Parameter names are lower-cased in the SPICE family; Spectre names are kept.
- **REQ-CMP-011** Aliases are mapped to one canonical name per device kind:

  | Kind | Canonical ← aliases |
  | --- | --- |
  | any | `m` ← `mult`, `multi` |
  | MOS | `nf` ← `nfing`, `fingers`; `w`, `l`, `ad`, `as`, `pd`, `ps`, `nrd`, `nrs`, `sa`, `sb`, `sd` unchanged |
  | `res` | `r` ← positional value, `value`, `res`, `resistance` |
  | `cap` | `c` ← positional value, `value`, `cap`, `capacitance` |
  | `ind` | `l` ← positional value, `value`, `ind`, `inductance` |
  | `diode` | `area` ← positional area; `pj` ← positional perimeter, `perim` |

  Users add aliases with `param_aliases` (per kind).
- **Defaults** — a parameter absent on one side compares against its default
  when one is known: `m = 1`, `nf = 1` (`param_defaults`, extendable), so that
  `M=1` written by one netlister and omitted by another is not a difference.
- **Units** — all numeric values are SI floats after
  [value parsing](../parsing/values-units-expressions.md); `W=0.42u` ≡
  `w=420n`.
- **Scaling** — the `scale` option is applied during elaboration.

## Effective MOS size

Merging and comparing need the total width of a MOS device:

```
w_total = w × m × (nf if mos_width_convention = "per_finger" else 1)
```

`mos_width_convention` is `total` by default (BSIM convention: `w` is the
total width of all fingers) and can be set per model glob, because some PDK
macro-models use the per-finger convention.

## Models

- Model names compare case-insensitively in the SPICE family.
- HSPICE bins (`nch.3`) are reduced to the family name.
- `model_map` declares equivalent model names across sides
  (`{ "nch" = "nch_svt" }`), for migrations and netlisters that rename models.

## Implementation notes (M4)

- `internal/compare/normalize` folds case when `name_case` is
  `insensitive`, or `auto` and a file of either side is in a SPICE family
  dialect (DSPF included). Nets of one side that normalise to the same
  name are never merged: `CMP-W-NAME-COLLISION` reports them and the name
  is not used for anchoring.
- Ground aliases are nets that are not internal to an instance whose
  normalised name is in `ground_aliases` (compared without case), plus the
  DSPF `*|GROUND_NET`; shorts are `.connect` pairs and `shorts`, looked up
  among the top-level nets. Capacitance pairs are re-keyed after merging;
  pairs that become intra-net are dropped and counted.
- The ports of a black box are matched without case when names are folded,
  unless two of its ports differ only by case.
- Parameter names are lower-cased except on Spectre devices; the
  positional value becomes `r`, `c`, `l`, `area` (diode) or `value`.
- With `merge_parallel_mos` on, every MOS device is rewritten through its
  effective totals (`w`, `nf`, `ad`, `as`, `pd`, `ps` × `m`, then `m = 1`),
  so that a single device with `m = k` compares with `k` merged fingers.
- A model that is an HSPICE bin of a family is keyed by the family name;
  `model_map` applies to side-A model keys. The mapped name is keyed like
  a model name: lower case for SPICE family devices or with case-insensitive
  names, so that `cell_map` pairs whose names differ in case match.
