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

Result: in both sections the family `nch` is *re-binned*: A `nch.2` is
`a-only`, B `nch.2` and `nch.3` are `b-only`, and the `family` row is
`identical` (same coverage); `nch.1` pairs with `nch.1`. Section `tt` has
no other difference, but its one-sided bins make it `mismatch`. Section
`ff` also has the section parameter `dvth_n` changed (−0.03 → −0.035) and,
through it, `vth0` of the paired bin `nch.1` (0.39 → 0.385).

## Choosing the mode

- **REQ-CMP-080** The option `compare_mode` (`auto`, `netlists`,
  `libraries`; default `auto`) selects the comparison. With `auto`, nvn
  MUST choose `libraries` when both sides are *libraries*, and `netlists`
  otherwise. A side is a library when either:
  1. its entry files define at least one library section (SPICE
     `.lib name` … `.endl`, Spectre `library` … `section`) and contain no
     element outside section definitions; or
  2. it defines at least one model and contains no element outside
     subcircuit definitions (a model file, possibly with macro-model
     `.subckt` wrappers around its cards).

  The choice is reported with `LIB-I-MODE`, which says why. A side made
  only of subcircuit definitions, with no model, is a cell library and
  keeps the netlist comparison of
  [all cells](hierarchy.md#all-cells-no-top-cell).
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
  - The entry files that define no section together form one **implicit
    section**, shown as `(file)`, in which they are read whole, in order.
    It takes the place of the first of them in the order of sections.
  - A section name is matched under the name-case rule of
    [REQ-INC-002](../input/includes-and-libraries.md#recognised-statements): case is
    ignored in SPICE family files and kept in Spectre files, so Spectre
    sections `tt` and `TT` are two sections.
  - Files reached in library mode are read in full (model cards and
    subcircuit bodies), whatever `model_libraries` says;
    `model_library_globs` does not apply.
  - The include guard (`include_once`) applies within one section: a file
    included by two sections is read for each of them.
  - A section name defined twice on one side (two entry files, or twice in
    one file) raises `LIB-E-DUPLICATE-SECTION`; the first definition is
    used and the run continues. Like the `INC-E-…` errors
    ([failure handling](../input/includes-and-libraries.md#failure-handling)),
    it makes batch mode exit with code 3 only with `--strict`.
  - The option `sections` (default: all) limits the comparison to the
    listed A section names (and their counterparts in B).
- Each file is **parsed once per side** and shared by every section that
  reaches it; what differs between sections is which statements are
  reached and the parameter values they are evaluated with. Sections are
  read in parallel ([parallelism](#determinism-parallelism-and-memory)).
- **Conditionals.** In library mode the parse keeps every branch of a
  conditional block (`.if` … `.endif`, Spectre `if`); the branch is chosen
  when a section is read, by evaluating the condition with that section's
  parameters read before it, so two sections reaching one file may take
  different branches (and reach different files). A condition that cannot be evaluated in a section takes the
  first branch and raises `LEX-W-CONDITION` for that section
  ([lexical rules](../parsing/lexical-rules.md#control-statements)).
- **Conditionals around section definitions** in an entry file decide
  which definitions exist. They are evaluated once for the side, with
  what a section sees before its own statements: the overrides (`-D`,
  *Parameters* boxes). A definition in a branch not taken is ignored, so a
  section defined once in each branch of one `.if` is not a duplicate, and
  elements in a branch not taken do not count for
  [library detection](#choosing-the-mode). A condition that cannot be
  evaluated takes the first branch and raises `LEX-W-CONDITION` once, for
  the side.
- The **content of a section** is what reading it defines: global
  parameters (`.param`, Spectre `parameters`), models, subcircuit
  definitions, encrypted blocks and Verilog-A includes. A parameter
  defined more than once in a section takes its **last** definition in
  reading order, and that value is used everywhere in the section,
  including by expressions read before it (as HSPICE does).
- Defines given on the command line (`-D`) or in the *Parameters* boxes
  ([REQ-IN-013](../input/sources.md#parameters)) override section
  parameters of the same name, on the side they apply to.

## Pairing sections

- **REQ-CMP-082** Sections MUST be paired by name, following the name-case
  rule of [normalisation](normalization.md#names) (`name_case = auto`: case
  is ignored when a file of either side is in a SPICE family dialect), then
  by `section_map` (`{ tt = "typical" }`, A name → B name), which takes
  precedence. The implicit sections of the two sides pair with each other
  by default. `(file)` may be used as a key or a value of `section_map`
  (and of `--section-map`, `sections`), so that a standalone corner file
  can be compared with one section of a sectioned library:
  `section_map = { "(file)" = "ff" }`, or `--section-map '(file)=ff'`. A
  section paired through `section_map` is no longer paired by name.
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
  cards. HSPICE `.option scalm` (model parameter scaling) is applied only
  to the L and W bin range bounds (`lmin`, `lmax`, `wmin`, `wmax`), on the
  side and in the section where it is set, before bins are paired and
  coverage is computed ([Bins](#bins)); fin and finger counts are not
  scaled. Every other card parameter is compared as written, and
  `LIB-W-SCALM` is raised.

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
  `lmin lmax wmin wmax nfinmin nfinmax nfmin nfmax`). The **dimensions of
  a family pair** are the pairs of which at least one bin, on either
  side, writes a bound; both sides of the pair therefore use the same
  dimensions, so a planar family is binned in (L, W) and a FinFET family
  in (L, NFIN) with the same defaults. Bin numbers are ignored (A `nch.3`
  may pair with B `nch.7`). L and W bounds are taken after `scalm`
  ([evaluating values](#evaluating-values)).
  - A bound that a bin does not write takes the simulator default: a
    missing `…min` is 0 and a missing `…max` is unbounded. A written L or
    W bound of 1 m or more after `scalm` (the BSIM default
    `lmax = wmax = 1`) is also taken as unbounded. When other bins of the family write that bound,
    `LIB-W-BIN-NO-RANGE` is raised; the bin is still paired by range.
  - Two bins pair when every bound of the family's dimensions is equal:
    0 and unbounded only with themselves, other values within 1e-9
    relative (`|a − b| ≤ 1e-9 · max(|a|, |b|)`).
  - **Equal ranges on one side.** When several bins of one family on one
    side have equal ranges, the bins with that range are ordered by bin
    number on each side and paired in that order (first with first); the
    extra bins of the longer list are one-sided. Each of them gets an
    **ordinal** (1, 2, … in that order) that is part of its key, so keys
    stay unique and stable whatever the number of workers (REQ-CMP-089);
    the ordinal is shown only when it is greater than 1 or a sibling
    exists (`nch L [1u, 5u) × W [100n, 10u) #2`). `LIB-W-BIN-OVERLAP` is
    raised as for any overlap.
  - Unpaired bins are `model` rows with status `a-only` or `b-only`.
  - Every name of `bin_range_params` must end in `min` or `max` and come
    with its counterpart (`lmin` with `lmax`); otherwise the value is
    invalid ([REQ-CFG-002](../config/presets-and-config.md)).
- Each family pair also gives one `family` row comparing the **coverage**
  of each side: the union of its bin boxes in the space of the family's
  dimensions (L, W; L, NFIN; plus NF when bounded), ranges being
  half-open (`lmin ≤ L < lmax`). Coverage uses the same tolerance as bin
  pairing: before the unions are computed, the bound values of each
  dimension, from both sides, are sorted and grouped so that consecutive
  values within 1e-9 relative fall in one group, and every value is
  replaced by the smallest value of its group. Bounds that pair bins
  therefore never leave a sliver covered by one side only. A dimension that one side never bounds
  spans [0, ∞) on that side. The row is `identical` when both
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
  `encrypted` row keyed by the **library path** of its file and its
  ordinal in that file, compared by the SHA-256 of its bytes (line
  endings normalised): `identical` or `mismatch`. Models defined inside a
  block are unknown to nvn; the row says so.
- Each `ahdl_include` reached gives an `ahdl` row keyed by the library
  path of the included file, compared by the SHA-256 of the file when it
  is found, `mismatch` when it is found on one side only.
- The **library path** of a file is its path relative to the directory it
  was resolved from (the directory of the entry file, or the include
  search path entry that found it), with `/` separators. Two files with
  the same base name in different directories (`nmos/models.inc`,
  `pmos/models.inc`) therefore have different keys, and a library moved
  as a whole to another directory keeps its keys.

## Rows, statuses and summary

| Row kind | Key | Compared |
| --- | --- | --- |
| `section` | section name (after `section_map`) | status of its content |
| `param` | section, parameter name | value |
| `model` | section, model name (bins: family, range and, for equal ranges, ordinal) | structural fields, parameters |
| `family` | section, family name | bin coverage |
| `subckt` | section, cell name | ports, devices |
| `encrypted` | section, library path, ordinal | SHA-256 |
| `ahdl` | section, library path | SHA-256 |

- Statuses are those of [parameter diff](parameter-diff.md#statuses):
  `identical`, `mismatch`, `a-only`, `b-only`, `waived` (`conn` does not
  occur). A `section` row is `mismatch` when any of its items is not
  `identical`, waived items aside. A `subckt` row is `mismatch` when the
  cell pair has at least one difference (the `differs` status of
  [subcircuit statuses](hierarchy.md#subcircuit-statuses)); the
  Subcircuits tab shows it with the same badge as in netlist mode.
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
  the worst status of its per-section rows (in the order `mismatch`,
  `a-only`, `b-only`, `waived`, `identical`; an item `a-only` in some
  sections and `b-only` in others is `mismatch`), `sections` = the
  sections where its row is not `identical` (waived rows included: they
  are differences, and the Sections matrix shows them with the waived
  glyph; the Models tab count and `--fail-on` leave them out),
  and the per-section rows as children. Grouping is a view setting; the
  stored rows are per section.
- Summary: sections paired / `a-only` / `b-only`; models identical /
  mismatch / `a-only` / `b-only`; structural changes; families re-binned
  and with coverage changes; section parameters changed; subcircuits
  differing; encrypted blocks differing.
- Waivers target library rows by kind, section (optional: all sections)
  and key ([waivers](waivers.md#library-targets)).
- Batch mode: `--fail-on topology` counts unwaived `a-only` and `b-only`
  rows, structural changes, coverage changes and subcircuit pairs whose
  topology differs (the `topology` verdict of the
  [pipeline](pipeline.md#result-summary) inside the cell), and ignores
  parameter value differences, in model cards and in cells alike. A
  re-binned family counts through its one-sided bin rows even when its
  coverage is identical: a re-cut changes which parameters some
  geometries get, and nvn does not compare them geometry by geometry.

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
  global scope of each side; for a binned family, the bin selected as
  below), the pair MUST get the flag `model_changed` and the list of
  differing card parameters (`modelcard`). With `model_cards` set to
  `flag` (default) the status is unchanged; with `mismatch` the pair
  becomes `mismatch`; with `ignore` cards are not compared.
- **Bin selection.** On each side, the selected bin is the one whose
  range contains the device's geometry in every dimension its family uses
  (see [Bins](#bins), defaults for missing bounds included): L, W, NFIN
  and NF taken from the instance after
  [geometry scaling](../parsing/values-units-expressions.md#geometry-scaling),
  W being the total width of the instance, not the width per finger
  ([OQ-19](../open-questions.md#resolved)). When that geometry cannot be
  evaluated, or no bin or more than one bin contains it, the cards of
  that pair are not compared: the pair gets no `model_changed` flag and
  `modelcard_reason` gives the reason (`geometry not evaluated`, `no bin`,
  `bins overlap`).

## Implementation notes (1.2 step 3)

- **Detection.** In rule 2 of [choosing the mode](#choosing-the-mode), a
  top-level `.subckt` counts as a macro-model wrapper only when it has
  parameters or a model card of its own. A model file that also defines
  plain cells (no parameters, no card) is compared as netlists, and
  `LIB-I-MODE` suggests `--libraries`.
- **Auto mode** reads both sides as netlists first and applies what that
  reading already shows: a side with an element outside subcircuit
  definitions, or with no section definition in its entry files and
  either no model or a subcircuit that is no macro-model wrapper, is not a
  library. Only otherwise are both sides read again as libraries and the
  mode chosen by REQ-CMP-080, so ordinary netlists are read once. When a
  model library is not read in full in netlist mode (`model_libraries`),
  the library reading decides.
- **Names in expressions** are resolved as the simulator does: without
  case in a section with a SPICE family file, with case when every file of
  the section is Spectre.
- **Structural `level`.** HSPICE `level` values that name a BSIM engine are
  matched with the Spectre model type: 49 and 53 with `bsim3v3`, 54 with
  `bsim4`, 72 with `bsimcmg`. Other levels are compared as numbers.
- **Range parameters** of a family's dimensions pair bins and give the
  coverage; they are not compared again as card parameters of a bin pair.
  The 1 m rule applies to written `lmax`/`wmax` bounds only.
- **`sections`** naming a section that A does not define raises
  `LIB-W-SECTION`, and so do `sections` or `section_map` set in a
  netlist comparison, where they are ignored.
- **Shared values.** A card reached by several sections is read once per
  side; values that depend on no parameter are evaluated once and only the
  others are kept per section (REQ-CMP-089).
- **Outputs.** `nvn compare --libraries` writes JSON (`mode = "libraries"`,
  `library` object with `sections_a`, `sections_b`, `summary` and `rows`)
  and CSV (`sections.csv`, `models.csv`, `model-params.csv`). The HTML
  report, the UI and interactive mode came with step 5. Macro-model
  subcircuits, encrypted blocks and Verilog-A (REQ-CMP-087, 088) came
  with step 4 (below).
- **Waivers** match library rows by kind, section, name, range and
  ordinal. Query waivers on library rows are rejected as not supported
  yet.

## Implementation notes (1.2 step 4)

- **Macro-model subcircuits.** The subcircuit definitions of each section
  pair are compared by the all-cells pipeline (REQ-CMP-022) run on the
  two sections' netlists, so models and parameters resolve in the
  section. A definition named like a device (`nch_rf`, which
  netlist mode reads as a transistor and keeps as a black box) is
  compared as a cell. A definition nested in another gives a row of
  its own, named by its path (`nch_rf.core`). Each cell is compared in every section that reaches
  it: the optional reuse of identical cells across sections is not done.
  Section pairs are compared one after the other, each on the whole pool.
- **Ports** are compared by order and name (the name-case rule): a
  different count, or a different name at a position, puts `ports` in
  `changed` and counts as a topology difference. Devices then match as in
  all-cells mode, ports of equal count anchoring by position. A `subckt`
  row has `cell` (`devices_a`, `devices_b`, `differences`, `ports_a`,
  `ports_b`, `topology`); `topology` is set by a port difference or by a
  one-sided or `conn` device or an unpaired net inside the cell, which
  `--fail-on topology` counts. Parameter differences of the devices make
  the row `mismatch` without `topology`.
- **Devices** of the compared cells are the result's `devices`, with
  `section` set and IDs numbered across sections; paths are prefixed with
  the cell name (`nch_rf.m0`) as in per-subcircuit mode. Nets and
  capacitance are not exported in library mode. Device rows are not
  waivable in library mode yet; a `subckt` waiver waives the cell row.
  Diagnostics of the cell comparisons are kept once (`CMP-I-ALL-CELLS`
  is dropped).
- **Encrypted blocks.** The digest covers the lines strictly between the
  start statement (`.prot`, `.protect`, Spectre `pragma protect
  begin_protected`) and the end statement (`.unprot`, `.unprotect`,
  `pragma protect end_protected`), or the end of the file, each line
  ending with LF; the markers themselves are not hashed, so `.prot` and
  `.protect` blocks with the same content are identical. The ordinal
  counts every block of the file in file order, whatever sections and
  conditionals select. A block whose file cannot be read again has no
  digest and is `mismatch`. Row summaries say that models defined inside
  are unknown to nvn.
- **Verilog-A.** In library mode `ahdl_include` (and HSPICE `.hdl`) paths
  are resolved like includes, never parsed; one not found raises
  `LIB-W-AHDL-NOT-FOUND` and is keyed by its path as written. The
  digest is that of the file's bytes. Found on one side only: `mismatch`
  (`file found in A only`); found on neither: `identical` (`file not
  found on either side`).
- **Library path.** Relative to the entry directory of the side (the
  directory of its first entry file, or the folder given), `..` allowed,
  for files found next to an including file, an entry file or in the
  working directory; relative to the search path entry for files found
  through a search path; the absolute path for a file named by one.

## Implementation notes (1.2 step 6)

- **Loaded cards.** A card is loaded when its `.model` statement is in a
  file read in full: a netlist file, or a model library with
  `model_libraries = full`. Cards of libraries read for declarations
  only are not compared. Only global cards are compared: a device whose
  model resolves to a `.model` local to its subcircuit (or to an
  enclosing definition), as a model or as a bin family of that name, is
  marked by elaboration and gets the reason `local model card`; it is
  never compared with a global card of the same name. Cards are
  compared only when both sides load at least one card, and a device is
  compared only when a card is found for its model on both sides; a bin
  may then compare with an unbinned card of the same name (its
  structural fields and parameters are compared as usual). A pair with a
  card on one side only gets `card not loaded` for the other side; a
  pair with no card on either side (a black box, a model of a library
  read for declarations) gets no reason.
- **Evaluation.** The cards of a side are evaluated once, in its global
  scope (top-level `.param`, *Parameters* boxes, `-D`), as a section of
  a library comparison; values that depend on no parameter are shared
  (REQ-CMP-089). `scalm` applies to the L and W bounds of bins.
- **Bin selection** is done during normalisation, before MOS totals and
  merges, so that the geometry is the instance's own: `l`, `w` (times
  `nf` with the per-finger width convention: the total width, not times
  `m`), `nf` (1 when not written), `nfin` and, for other dimensions of
  `bin_range_params`, the instance parameter named by the prefix. A
  device that names a bin directly (`nch.2`) uses that card. The
  dimensions of a family are those its bins bound on that side; bounds
  are compared with the bin-pairing tolerance. Devices merged by
  reduction keep their card when every merged device selected the same
  one; otherwise their cards are not compared (`merged devices use
  different cards`).
- **Comparison.** Each distinct pair of selected cards is compared once,
  in parallel, at classification: changing `tolerance`, ignored
  parameters, `model_param_defaults` or `model_cards` reclassifies
  without re-running (REQ-CMP-002). The range parameters of bins are
  not compared (they select the bin).
- **Fields.** A device row gets `model_changed`, `modelcard` (differing
  structural fields first, then parameters), `modelcard_summary`
  (`vth0 0.42 → 0.43`), `card_a` and `card_b` (the compared cards) when
  the cards differ, and `modelcard_reason` when they could not be
  compared (`no bin`, `geometry not evaluated`, `bins overlap`,
  `merged devices use different cards`, `local model card`, `card not
  loaded`): one reason when both sides give the same one, otherwise the
  reason of each side that has one, followed by ` in A` or ` in B` and
  joined by commas (`no bin in A, bins overlap in B`). With `model_cards = mismatch`, a
  differing pair also lists `modelcard` in `changed`, an `identical` pair
  becomes `mismatch` and the summary ends with
  `model card: vth0 0.42 → 0.43`.
- **Interface and exports.** The Devices view shows a *card* marker,
  the detail panel a *Model card* section, and the query field
  `modelchanged` filters pairs; `devices.csv` has `model_changed` and
  `modelcard` columns. The HTML report lists pairs whose cards differ
  with the differences (an `identical` pair is not counted as one) and
  adds `model card: …` to their difference text. `model_cards` is set
  through the Load screen's extra options and can be changed on a
  finished run (`PATCH /runs/{run}/classification`), which reclassifies
  without re-running.
- Golden cases `model-card-changed` (flag), `model-card-library`
  (library section, `mismatch`, per-finger width, merged devices) and
  `model-card-local` (cards local to subcircuits).

## Not compared

- Model equations and their results (curves, operating points).
- Liberty, SPEF or any non-SPICE library format.
- Bodies of Verilog-A files (compared by digest only).
- Instance-dependent binning of a netlist: in library mode there are no
  instances.
