# Parameter diff and statuses

> Status: Draft
> Related: [matching](matching.md), [normalisation](normalization.md), [waivers](waivers.md),
> [Devices view](../ui/screens/devices.md)

## Which parameters are compared

For a device pair, the compared set is the union of the normalised parameter
names of both devices, then:

1. if `compare_params` is set (allow-list), keep only those;
2. remove `ignore_params` (global list; preset *Schematic vs post-layout*:
   `ad as pd ps nrd nrs sa sb sd`);
3. remove per-model ignores `ignore_params_for` (`[{ model = "nch*",
   params = ["w"] }]`), created by the *Ignore "w" for this model* action.

`model` is compared like a parameter (after `model_map`). Ignored parameters
are still shown, struck through, in the detail panel.

## Numeric comparison

- **REQ-CMP-050** Two numeric values `a` (side A) and `b` (side B) are equal
  when `|b − a| ≤ max(rel × max(|a|, |b|), abs)`, where `rel` is the
  tolerance for that parameter (`tolerance`, default `0.5%`, overridable per
  parameter with `tolerance_per_param`) and `abs` the absolute tolerance
  (`abs_tolerance_per_param`, default 0).
- **REQ-CMP-056** Two values that differ by no more than 10⁻¹² in relative
  terms MUST be equal at any tolerance, 0 included, and their delta is 0.
  Such a gap only tells how a value was computed: the widths of parallel
  devices `0.6u + 1.1u` and `1.2u + 0.5u` differ by 10⁻¹⁶ once added in
  binary, and so do `3*0.1u` and `0.3u`. The same holds for the totals of
  [capacitance pairs](capacitance.md#comparison) and of the
  [resistance per net](resistance.md), and where a reduction requires equal
  parameters. The sums of the [reductions](reduction.md) carry their
  rounding errors along, so that a merge of any number of devices stays
  below that limit.
- The displayed delta is relative to the reference: `Δ = (b − a) / |a|`,
  shown as `+7.1 %`. When `a = 0`, the delta is shown as an absolute value
  with "(new)".
- A parameter missing on one side is compared with its
  [default](normalization.md#parameters) when known, otherwise it is a
  difference shown as `—`.
- Values that could not be evaluated compare by normalised expression text
  (case-folded in the SPICE family, white space removed).

### Drain and source parameters

- **REQ-CMP-053** `d` and `s` of a MOS device are permutable. When the
  drain of the A device corresponds to the source of the B device, `ad`
  MUST be compared with `as`, `pd` with `ps` and `nrd` with `nrs`, and the
  reverse. The values of B are listed under the names of A, as its nets are
  listed under the terminals of A. A device whose `d` and `s` are on the
  same net is compared name by name.

### Expressions that cannot be evaluated

- **REQ-CMP-052** When two values that differ as text cannot both be
  evaluated (an undefined name, `1p*number` against `2p*number`), their
  relative difference MUST be computed when it does not depend on the
  undefined names: both expressions are evaluated with every name given
  the same sample value on both sides, for five samplings (positive,
  negative, near zero on both sides of 0, and large, so that `abs()`,
  `max()` and conditions on a name are not taken for a constant ratio),
  then once for each term of each sum, to see that term alone: the names
  of the other terms are near 0 (a name that is only divided by is very
  large) and all other names near 1. In `k*1f + cpar`, `cpar` is added to
  a capacitance and `k` multiplies one: with `cpar` near 0 and `k` near 1,
  `k*1f + cpar` and `k*2f + cpar` differ, as do `cpar+1f` and `cpar+2f`
  (REQ-CMP-056). The arguments of `max()` are seen alone in the same way,
  and those of `min()` also with the names of the others very large:
  `max(w*l,1f)` and `max(w*l,2f)` differ. A term for which both
  expressions are 0 tells nothing and is left out;
  when the ratio B / A is the same for all of them, the difference is
  `(b − a) / |a|` as for numbers when the sign of A is the same for all
  samplings too, and `B / A − 1` (the difference for a positive A) when
  that sign depends on the names (`1p*number` → `2p*number` is +100 %).
  It is shown and filtered like a numeric delta and compared with the
  relative tolerance (`number*1p` and `1p*number` are then equal).
  No ratio is computed for an expression with more than 64 terms
  or arguments of `max()` and `min()`.
  Otherwise expressions that are the same but for numbers within the
  relative tolerance (`3+number` and `3.003+number`) are equal, and other
  values stay a text difference without a percentage. A
  number on one side and an expression on the other are compared the same
  way (`2p` against `1p*number` depends on `number`: no percentage).
- Defining the names on the Load screen (*Parameters*, see
  [sources](../input/sources.md#parameters)) or with `-D` evaluates the
  values instead. Capacitance pairs compare such values factor by factor
  ([REQ-CMP-066](capacitance.md#values-that-cannot-be-evaluated)).

## Statuses

| Status | Badge | Condition |
| --- | --- | --- |
| `identical` | — | Paired; every pin on paired nets; all compared parameters equal. |
| `mismatch` | `≠ Param` | Paired; every pin on paired nets; at least one compared parameter differs. |
| `conn` | `≠ Nets` | Paired by partial matching; at least one pin on a net that is not the counterpart. Parameter differences are listed too. |
| `a-only` | `A only` | Only in A. |
| `b-only` | `B only` | Only in B. |
| `waived` | `Waived` | One of the above (not `identical`) covered by a valid waiver; the underlying status is kept. |

The `conn` status is an addition to the original design (which only showed
parameter mismatches and one-sided devices); it is needed when topology
differs.

## Derived fields per device pair

| Field | Use |
| --- | --- |
| `delta_max` | Largest `\|Δ\|` over compared numeric parameters; default sort and `delta>` filter. |
| `changed` | List of differing parameter names; `param:` filter, parameter facet. |
| `summary` | Short text for the table: `w 420n → 450n`, `r 120 → 135 Ω`, `Σw 1.6u → 1.52u (2 merged)`, `Not found in B`. At most two parameters, then `+N more`. |
| `terminals` | Per role: A net, B net, whether paired, and the pairing method of the net (`auto-mapped` badge when not by name). |
| `explanation` | Pairing method in words, e.g. "Matched by connectivity — 4/4 terminals, same model. Names differ." |
| `model_changed`, `modelcard` | The model cards of the pair differ, and which card parameters; with `modelcard_summary`, `card_a`, `card_b` and `modelcard_reason` ([REQ-CMP-090](model-libraries.md#model-cards-in-netlist-comparisons), [implementation notes](model-libraries.md#implementation-notes-12-step-6)). |

## Reclassification

Tolerance, parameter ignores and waivers can change on the results screen; the
statuses and counts are recomputed from stored values without re-matching
([pipeline](pipeline.md#re-evaluation-without-re-matching)).

## Implementation notes (M4)

- `internal/compare/diff` classifies device pairs from a stored matching;
  `Compare.Classify` can run again after the options change (REQ-CMP-002).
- A pair is `conn` when any pin is not on the counterpart net, whatever
  the pairing method; otherwise `mismatch` or `identical`.
- `model` is listed as a parameter only when the model keys differ, which
  needs `match_model = false`: names that `model_map` declares equivalent
  have the same key and are not listed.
- Summaries format values with `units.Format` and add ` Ω` (`r`), ` F`
  (`c`) and ` H` (`l` of an inductor); `Σ` and `(N merged)` are added when
  either device is the result of a merge.
