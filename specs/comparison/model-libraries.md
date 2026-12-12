# Model library comparison

> Status: Draft
> Related: [includes and libraries](../input/includes-and-libraries.md), [parameter diff](parameter-diff.md),
> [normalisation](normalization.md#models), [hierarchy](hierarchy.md#all-cells-no-top-cell),
> [Models screen](../ui/screens/models.md), [ADR-0008](../adr/0008-model-library-comparison.md)

A **library comparison** compares two SPICE model libraries instead of two
circuits: A is the reference library, B the candidate. It answers questions
such as "what changed between PDK v1.3 and v1.4?", "is the `ff` corner of
the new release the same as before?" or "does the Spectre export of this
library describe the same models as the HSPICE one?".

nvn compares what the files **declare**: library sections, section
parameters, model cards (bins included), macro-model subcircuits and
encrypted blocks. It never evaluates model equations (no I–V curves, no
simulation). Liberty timing libraries (`.lib` files of standard-cell
characterisation) are a different format and are not read
([vision](../product/vision.md#non-goals-v1)).

## Example

```spice
* A: models_v13.lib
.lib tt
.param dvth_n=0
.include 'all.spice'
.endl tt

.lib ff
.param dvth_n=-0.03
.include 'all.spice'
.endl ff

* all.spice (A)
.model nch.1 nmos level=54 version=4.5 lmin=20n lmax=1u wmin=100n wmax=10u vth0='0.42+dvth_n' toxe=1.8n
.model nch.2 nmos level=54 version=4.5 lmin=1u  lmax=20u wmin=100n wmax=10u vth0='0.40+dvth_n' toxe=1.8n
```

```spice
* B: models_v14.lib — same sections, ff shifted and nch re-binned
.lib tt
.param dvth_n=0
.include 'all.spice'
.endl tt

.lib ff
.param dvth_n=-0.035
.include 'all.spice'
.endl ff

* all.spice (B)
.model nch.1 nmos level=54 version=4.5 lmin=20n lmax=1u  wmin=100n wmax=10u vth0='0.42+dvth_n' toxe=1.8n
.model nch.2 nmos level=54 version=4.5 lmin=1u  lmax=5u  wmin=100n wmax=10u vth0='0.40+dvth_n' toxe=1.8n
.model nch.3 nmos level=54 version=4.5 lmin=5u  lmax=20u wmin=100n wmax=10u vth0='0.40+dvth_n' toxe=1.8n
```

Result: section `tt` identical in its models; section `ff` has the section
parameter `dvth_n` changed (−0.03 → −0.035) and, through it, `vth0` of every
`nch` bin; in both sections the family `nch` is *re-binned* (A `nch.2` is
`a-only`, B `nch.2` and `nch.3` are `b-only`) with the same coverage.

## Choosing the mode

- **REQ-CMP-080** The option `compare_mode` (`auto`, `netlists`,
  `libraries`; default `auto`) selects the comparison. With `auto`, nvn
  MUST choose `libraries` when both sides are *libraries*, and `netlists`
  otherwise. A side is a library when either:
  1. its entry files define at least one library section (SPICE
     `.lib name` … `.endl`, Spectre `library` … `section`) and contain no
     element outside section definitions; or
  2. it defines models and contains no element and no subcircuit
     definition (a plain model file).

  The choice is reported with `LIB-I-MODE`, which says why. A side made
  only of subcircuit definitions is a cell library and keeps the
  netlist comparison of [all cells](hierarchy.md#all-cells-no-top-cell).
  `--libraries` / `--netlists` (or the Load screen switch) force the
  mode.

## Reading a library side

- **REQ-CMP-081** The **sections of a side** are the sections defined in
  its entry files, in file order. Each section MUST be read as a
  simulator reads `.lib 'entry' name`: only the statements between
  `.lib name` and `.endl` (or `section name` and `endsection`), with every
  include and every `.lib path section` call made from inside them,
  recursively, under the rules of
  [includes and libraries](../input/includes-and-libraries.md)
  (REQ-INC-002…006). Statements of the entry file outside any section are
  not part of any section.
  - An entry file that defines no section forms one **implicit section**,
    shown as `(file)`, read whole.
  - Files reached in library mode are read in full (model cards and
    subcircuit bodies), whatever `model_libraries` says;
    `model_library_globs` does not apply.
  - The include guard (`include_once`) applies within one section: a file
    included by two sections is read for each of them.
  - A section name defined twice on one side (two entry files, or twice in
    one file) raises `LIB-E-DUPLICATE-SECTION`; the first definition is
    used.
  - The option `sections` (default: all) limits the comparison to the
    listed A section names (and their counterparts in B).
- Each file is **parsed once per side** and shared by every section that
  reaches it; what differs between sections is which statements are
  reached and the parameter values they are evaluated with. Sections are
  read in parallel ([parallelism](#determinism-parallelism-and-memory)).
- The **content of a section** is what reading it defines: global
  parameters (`.param`, Spectre `parameters`; a later definition replaces
  an earlier one, as in a simulator), models, subcircuit definitions,
  encrypted blocks and Verilog-A includes.
- Defines given on the command line (`-D`) or in the *Parameters* boxes
  ([REQ-IN-013](../input/sources.md#parameters)) override section
  parameters of the same name, on the side they apply to.

## Pairing sections

- **REQ-CMP-082** Sections MUST be paired by name, following the name-case
  rule of [normalisation](normalization.md#names) (`name_case = auto`: case
  is ignored when a file of either side is in a SPICE family dialect), then
  by `section_map` (`{ tt = "typical" }`, A name → B name), which takes
  precedence. The implicit sections of the two sides pair with each other.
  A `section_map` entry that names a section absent from its side raises
  `LIB-W-SECTION-MAP`.
- An unpaired section is a `section` row with status `a-only` or `b-only`;
  its content is counted but not compared item by item.

## Evaluating values

- **REQ-CMP-083** Model parameters and section parameters MUST be
  evaluated in the scope of their section: section parameters, then
  overrides (`-D`, *Parameters* boxes), with the expression rules of
  [values](../parsing/values-units-expressions.md). Both the expression
  text and the value are kept.
- Two values are compared by value: `vth0='0.42+dvth_n'` and `vth0=0.42`
  are identical when `dvth_n = 0` in that section. When the values are
  equal and the normalised expression texts differ, the item is still
  `identical` and the parameter is marked `expr_changed` (shown in the
  detail panel, filterable).
- Values that cannot be evaluated follow
  [REQ-CMP-052](parameter-diff.md#expressions-that-cannot-be-evaluated).
- Geometry scaling (`.option scale`) applies to instances, not to model
  cards. HSPICE `.option scalm` (model parameter scaling) is not applied:
  values are compared as written and `LIB-W-SCALM` is raised.

## Pairing and diffing models

- **REQ-CMP-084** In a section pair, models MUST be paired by normalised
  name (name-case rule, then `model_map`). Bins are paired as described in
  [Bins](#bins). For a model pair:
  1. **Structural fields** are compared first: the device kind and raw type
     after [classification](../parsing/device-classification.md) (`nmos`,
     Spectre `bsim4` with `type=n`, …), `level` and `version`. Any
     difference makes the pair `mismatch` with `structural = true`; these
     fields are listed first in `changed`.
  2. **Parameters**: the union of the normalised parameter names (lower
     case in the SPICE family) of both cards, filtered by `compare_params`,
     `ignore_params` and `ignore_params_for` (whose `model` glob matches the
     model or family name), compared with the tolerances of
     [REQ-CMP-050](parameter-diff.md#numeric-comparison).
- A parameter written on one side only is compared with
  `model_param_defaults` (a list of `{ model = glob, params = { name =
  value } }`, empty by default) when it gives a value; otherwise it is a
  difference shown as `—`. nvn has no built-in model defaults: they depend
  on the model and its version.
- Changing tolerances or ignored parameters reclassifies the result without
  re-reading or re-pairing (REQ-CMP-002 applies to library results).

## Bins

HSPICE and Spectre bins `nch.1`, `nch.2`, … form the **family** `nch`
([device classification](../parsing/device-classification.md)). Releases
often re-number or re-cut bins, so bin numbers are not a pairing key.

A bin is valid for a box of device geometry. Planar technologies bound it
in length and width (`lmin`/`lmax`, `wmin`/`wmax`); FinFET technologies,
whose width is a number of fins, bound it in length and fin count
(`nfinmin`/`nfinmax`); some libraries also bound the number of fingers
(`nfmin`/`nfmax`). Most libraries compared with nvn are planar; FinFET
libraries MUST work without configuration.

- **REQ-CMP-085** Bins of a family MUST be paired by their **range**: the
  values of the range parameters, evaluated in the section. The
  candidates are the `…min`/`…max` pairs of `bin_range_params` (default
  `lmin lmax wmin wmax nfinmin nfinmax nfmin nfmax`); a family uses the
  pairs of which at least one bin of either side writes a bound, so a
  planar family is binned in (L, W) and a FinFET family in (L, NFIN)
  with the same defaults. Two bins pair when every used bound is equal
  within 1e-9 relative; bin numbers are ignored (A `nch.3` may pair with
  B `nch.7`).
  - A bin missing a bound that its family uses is paired by bin number
    with the bin of the same number, if that one also lacks it;
    `LIB-W-BIN-NO-RANGE` is raised.
  - Unpaired bins are `model` rows with status `a-only` or `b-only`.
- Each family pair also gives one `family` row comparing the **coverage**
  of each side: the union of its bin boxes in the space of the used
  dimensions (L, W; L, NFIN; plus NF when bounded), ranges being
  half-open (`lmin ≤ L < lmax`). Families that use different dimensions
  on the two sides have no bin pairs and a coverage `mismatch`. The row is `identical` when both
  coverages are the same, even when the bins differ (it then says
  *re-binned*), and `mismatch` with `coverage` in `changed` otherwise; its
  detail lists the areas covered by one side only.
- Within one side, `LIB-W-BIN-OVERLAP` reports two bins whose ranges
  overlap and `LIB-W-BIN-GAP` a hole inside the bounding box of a family.

## Section parameters

- **REQ-CMP-086** With `compare_section_params = true` (default), the
  global parameters of a section pair MUST be compared by name (name-case
  rule) and value, giving `param` rows. Section parameters that only feed
  model cards are compared too: a corner change is then shown both at its
  cause (`dvth_n`) and on the model parameters it moves (`vth0`).

## Macro-model subcircuits

- **REQ-CMP-087** Subcircuit definitions of a section pair MUST be paired
  by normalised name (and `cell_map`) and compared like the cell pairs of
  [all-cells mode](hierarchy.md#all-cells-no-top-cell) (REQ-CMP-022):
  ports by order and name, then devices matched by topology inside the
  cell, models resolved in the section. Each pair gives a `subckt` row
  with its status and number of differences; its devices appear in the
  Devices view with the `section` field set.
- A cell whose evaluated content is the same in several sections (same
  definition, same values of every parameter it uses) MAY be compared once
  and the result reused, provided the rows are the same as comparing it in
  each section.

## Encrypted blocks and Verilog-A

- **REQ-CMP-088** Encrypted blocks (`.prot`/`.unprot`, `pragma protect`)
  are never decrypted. Each block reached by a section MUST give an
  `encrypted` row keyed by the base name of its file and its ordinal in
  that file, compared by the SHA-256 of its bytes (line endings
  normalised): `identical` or `mismatch`. Models defined inside a block
  are unknown to nvn; the row says so.
- Each `ahdl_include` reached gives an `ahdl` row keyed by the base name
  of the included file, compared by the SHA-256 of the file when it is
  found, `mismatch` when it is found on one side only.

## Rows, statuses and summary

| Row kind | Key | Compared |
| --- | --- | --- |
| `section` | section name (after `section_map`) | status of its content |
| `param` | section, parameter name | value |
| `model` | section, model name (bins: family and range) | structural fields, parameters |
| `family` | section, family name | bin coverage |
| `subckt` | section, cell name | ports, devices |
| `encrypted` | section, file base name, ordinal | SHA-256 |
| `ahdl` | section, file base name | SHA-256 |

- Statuses are those of [parameter diff](parameter-diff.md#statuses):
  `identical`, `mismatch`, `a-only`, `b-only`, `waived` (`conn` does not
  occur). A `section` row is `mismatch` when any of its items is not
  `identical`, waived items aside.
- Derived fields per row: `changed`, `delta_max`, `summary`
  (`vth0 0.39 → 0.385`, `type nmos → pmos`, `re-binned: 2 → 3 bins`,
  `Not found in B`), `structural`, `expr_changed`, `sections` (in grouped
  rows, see below).
- Rows are ordered by A section order (B-only sections after, in B order),
  then by kind in the order of the table above, then by key. Row IDs are
  derived from the kind and key, so they are stable between runs.
- **Grouping across sections.** Most models are shared by every section,
  so a change in a common file appears once per section. Results can be
  grouped by item (kind and key without section): one row per item, with
  the worst status, `sections` = the sections where it is not identical,
  and the per-section rows as children. Grouping is a view setting; the
  stored rows are per section.
- Summary: sections paired / `a-only` / `b-only`; models identical /
  mismatch / `a-only` / `b-only`; structural changes; families re-binned
  and with coverage changes; section parameters changed; subcircuits
  differing; encrypted blocks differing.
- Waivers target library rows by kind, section (optional: all sections)
  and key ([waivers](waivers.md#library-targets)).
- Batch mode: `--fail-on topology` counts unwaived `a-only` and `b-only`
  rows, structural changes, coverage changes and subcircuit differences,
  and ignores parameter value differences.

## Determinism, parallelism and memory

- **REQ-CMP-089** Library results MUST follow REQ-CMP-001: the same rows,
  statuses, order and IDs whatever the number of workers. Sections are
  read in parallel, and section pairs and models within a section pair
  are evaluated and compared in parallel; outputs are merged in row order.
- Model parameter values that do not depend on section parameters SHOULD
  be evaluated once per side and shared by every section, so that memory
  grows with the number of distinct values, not with sections × models ×
  parameters.
- Library inputs are small next to netlists (class S or M,
  [performance](../architecture/performance.md)); the memory pre-check
  counts each parsed file once and each distinct evaluated value once.

## Model cards in netlist comparisons

A netlist comparison already pairs devices by model name. When the model
cards themselves are loaded, a change in a card is otherwise invisible.

- **REQ-CMP-090** In netlist mode, when the cards of the models of a
  paired device are loaded on both sides (`model_libraries = full`, or
  `.model` statements written in the netlist), and they differ under the
  rules of [REQ-CMP-084](#pairing-and-diffing-models) (evaluated in the
  global scope of each side; for a binned family, the bin selected by the
  device's `l` and `w`), the pair MUST get the flag `model_changed` and
  the list of differing card parameters (`modelcard`). With `model_cards`
  set to `flag` (default) the status is unchanged; with `mismatch` the
  pair becomes `mismatch`; with `ignore` cards are not compared.

## Not compared

- Model equations and their results (curves, operating points).
- Liberty, SPEF or any non-SPICE library format.
- Bodies of Verilog-A files (compared by digest only).
- Instance-dependent binning of a netlist: in library mode there are no
  instances.
