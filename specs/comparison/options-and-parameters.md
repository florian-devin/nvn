# Simulator options and global parameters

> Status: Draft
> Related: [IR](../parsing/intermediate-representation.md#simulator-options), [values](../parsing/values-units-expressions.md),
> [parameter diff](parameter-diff.md), [waivers](waivers.md), [CLI](../cli/nvn-command.md),
> [exports](../reports/exports.md), [Options screen](../ui/screens/options.md)

A netlist carries simulation settings besides its circuit: simulator
options (`.option reltol=1e-4 post`, Spectre `opts options reltol=1e-4`),
the temperature (`.temp 27`) and global parameters (`.param vdd=0.8`,
Spectre `parameters vdd=0.8`). Two netlists of the same circuit that
differ only in these settings simulate differently, so nvn reads them on
every side, lists them for one netlist (`nvn parse --settings`) and
compares them between two netlists (`nvn compare`, the *Options* tab).
Requested by the product owner on 2026-12-20, for every simulator nvn
reads.

## Vocabulary

- A **setting** is one name with its value on one side: an **option**
  (from an option statement or `.temp`) or a **global parameter** (a
  top-level `.param` or Spectre `parameters`).
- A **definition** is one occurrence of a setting in the files: its
  statement, value and location. A setting defined several times has
  one **effective** definition and **overridden** ones, except a
  [cumulative option](#cumulative-options), whose definitions are all
  effective.

## Reading

### Option statements per dialect

| Dialect | Statements read as options |
| --- | --- |
| [generic SPICE](../parsing/dialects/spice-generic.md), [HSPICE](../parsing/dialects/hspice.md), [Eldo](../parsing/dialects/eldo.md) | `.option`, `.options`, `.opt`, `.opts`; `.temp` (option `temp`) |
| [CDL](../parsing/dialects/cdl.md) | as generic SPICE; the `*.` directives stay [CDL records](../parsing/dialects/cdl.md#directives), not options |
| [Spectre](../parsing/dialects/spectre.md) | `name options p=v …` (`simulatorOptions options …` included); `simulator lang=spice` parts as SPICE |
| [DSPF](../parsing/dialects/dspf.md) | as generic SPICE (extraction outputs rarely have any) |
| [SPEF](../parsing/dialects/spef.md) | none: a SPEF side has no settings |

- **REQ-PAR-060** Every option statement reached while reading a side
  MUST give one definition per option it sets, in reading order, with
  the option name as written, its value (raw text, and the number when
  it is a literal), whether it is a **flag** (an option written without
  a value, such as `post` in `.option post`), the dialect of the
  statement, the Spectre statement name (`opts` in `opts options …`),
  the enclosing subcircuit when the statement is inside one, and the
  location of its statement (as for element parameters, the options of
  one statement share its location). A flag has no value: the JSON
  outputs leave `value` out. Nothing is dropped: the options nvn uses itself (`scale`,
  `scalm`, `search`) are definitions too.
- Values follow the [lexical rules](../parsing/lexical-rules.md): a
  value is one token, a quoted string or an expression (`'…'`, `{…}`);
  `.option scale=1e-6 post method=gear` gives three definitions.
  Spectre options are always `name=value`. A `.temp` with several values
  (`.temp 0 27 125`) is one definition of `temp` whose raw value is the
  list as written, with no number.
- Option statements are read where nvn reads statements: inside taken
  `.if` branches, included files and the library sections reached, up to
  `.alter`. A statement in an unreached section or branch gives nothing.
  Statements inside a `.subckt` are global settings in every simulator
  nvn reads; they are kept with their subcircuit for display only.
- The definitions nvn adds itself are marked with their origin instead
  of a location: `--set netlist.scale` (`origin = "config"`). `-D`
  values are not options: they override global parameters (below).

### Global parameters

- **REQ-PAR-061** Every top-level parameter definition (`.param`,
  `.params`, Spectre `parameters` outside a subcircuit) MUST be kept in
  reading order with its location, including a parameter defined twice.
  Subcircuit parameters are defaults of a definition and are compared
  through the devices they size, not as settings.
- A `-D NAME=VALUE` (or a Load screen parameter) overrides the parameter
  of that name: it is the effective definition, with `origin = "define"`,
  and the file definitions are overridden.
- A definition read from a **model library file** (a file matched by
  `model_library_globs`, reached through `.lib path section` or a
  Spectre `include … section=`, and the files they include:
  [REQ-INC-007](../input/includes-and-libraries.md#model-libraries)) is
  marked `library = true`, with its section. A PDK corner section often
  defines hundreds of parameters: they are kept (expressions of the
  netlist use them) but are not settings by default. `nvn parse
  --settings` counts them and lists them only with `--library`, and the
  comparison pairs them only with `compare_library_params = true`
  (default `false`). A parameter defined both in a library file and in
  a netlist file is a setting when its effective definition is in a
  netlist file. Options are never library definitions: an option
  statement in a library file applies to the simulation and is a setting.

### Effective definition

- **REQ-PAR-062** The effective definition of a setting MUST be its last
  definition in reading order, as the simulators nvn reads apply it; the
  others are overridden. Setting names are compared **without case** in
  every dialect, Spectre included, as nvn already does for parameter
  names (the expression scope and `ir.Key` fold case; see the
  [Spectre implementation notes](../parsing/dialects/spectre.md#implementation-notes-m3)):
  `Temp` and `temp` in one Spectre side are one setting, the later one
  effective. The spelling of the effective definition is kept for
  display. A setting
  defined more than once with different values raises `PAR-I-OVERRIDDEN`
  at the effective definition, with the overridden locations as related
  locations (one diagnostic per setting). A parameter whose
  definitions are all library definitions (below) raises nothing: PDK
  corner sections redefine parameters by design.
- Reading order is the order of statements in the include tree (an
  include is read where it stands), independent of chunks and workers
  ([REQ-PAR-052](../parsing/chunked-parsing.md)).

### Cumulative options

Some options pass a command to the simulator and may be repeated: every
occurrence counts. nvn knows one, `xa_cmd` (PrimeSim XA / CustomSim):

```spice
.option xa_cmd="set_dc_option -method spice"
.option xa_cmd="set_multi_core -core 2"
.option xa_cmd="set_speed_scale 0 0.25"
```

- **REQ-PAR-063** Each definition of a cumulative option MUST be a
  setting of its own, effective, in reading order, with its value and
  location: none overrides another and none raises `PAR-I-OVERRIDDEN`.
  This holds in every dialect, for the name without case, and for
  several occurrences in one statement. The counts of options count each
  definition.

### Cost

The definitions grow with the number of option and parameter statements,
not with the number of devices; a 100 GB extraction output usually has a
handful. They are collected by each chunk's parser and merged in chunk
order like other statements, so they add no pass over the files and no
per-device memory.

## Listing one netlist: `nvn parse --settings`

- **REQ-CLI-031** `nvn parse --settings [options|params|all] PATH...`
  MUST print the settings of the side instead of the parse report: the
  options, then the global parameters, each sorted by name, with the
  effective value, `flag` for a flag, the location of the effective
  definition (`file:line`, or its origin), and the overridden
  definitions indented under it. `all` is the default. Each list shows
  at most `--max-settings N` settings (default 50, `0` lists them all)
  and ends with `… K more (--max-settings 0 lists them all)`; library
  parameters are counted on one line (`+ 412 library parameters
  (--library lists them)`) unless `--library` is given.

```
Options (4)
  method   gear              top.cir:3
  post     flag              top.cir:3
  reltol   1e-4              models/opts.inc:12
    overridden: 1e-3         top.cir:4
  temp     27                top.cir:5
Parameters (2)
  vdd      0.8               top.cir:7
  wn       0.42u             -D
```

- With `--json FILE` it writes a `nvn.parse-settings/1` document
  instead of the IR: `side`, `files` (the indexes used by locations:
  the path of each file a listed location cites, relative to the
  working directory when below it, and `""` for the other files),
  `options` and `params`, each a list sorted by name of `{name, value,
  flag, dialect, statement, subckt, loc, origin, overridden}`, where
  `value` is a [value](../parsing/intermediate-representation.md#implementation-notes-m2)
  and `overridden` lists the earlier definitions in the same shape.
  Each entry also has `library` (and `section`). Names are written as
  in the effective definition; the lists are sorted by lower-case name.
  `--max-settings` and `--library` bound the lists as in text, and the
  document counts what it leaves out (`omitted`: `options`, `params`,
  `library_params`). A bounded list (`--max-settings` other than `0`)
  also keeps only the last 3 overridden definitions of each setting and
  counts the others in `overridden_more` (text: `… K earlier
  definitions`).
- A [cumulative option](#cumulative-options) has one line, or one JSON
  entry with `cumulative: true`, per definition, in reading order:

```
  xa_cmd  "set_dc_option -method spice"  option:4
  xa_cmd  "set_multi_core -core 2"       option:5
```
- `--settings` cannot be combined with `--tree` or `--sections`
  (usage error); it ignores `--json-detail`.
- The default parse report and `--json-detail summary` count the
  settings (`options`, `params`, `library_params`); the IR (`--json`)
  holds every definition ([IR](../parsing/intermediate-representation.md#simulator-options)).

### Brief report: `nvn parse --brief`

- `--brief` prints, instead of the report, a text whose size does not
  grow with the inputs: entry files (at most `--max-diagnostics`) with
  dialects, the number of files read and of unresolved includes, top
  cell candidates (at most 5), counts of subcircuits, elements per kind,
  nets, models, options, global parameters and library parameters,
  diagnostic counts per severity and the first `--max-diagnostics`
  diagnostics, then the hint `Settings: nvn parse --settings`. It is the
  text form of `--json-detail summary` and is what the MCP `parse` tool
  returns by default ([MCP server](../cli/nvn-command.md#mcp-server-nvn-mcp)).

## Comparing two netlists

### Pairing

- **REQ-CMP-100** In netlist mode, with `compare_settings = true`
  (default), the effective settings of the two sides MUST be paired by
  kind (option or parameter) and name, compared without case on every
  side ([REQ-PAR-062](#effective-definition)), after `option_map` (`{ "a name" = "b name" }`, applied
  to options only). Each pair, and each setting found on one side only,
  gives a **settings row**.
- Option names are never translated between simulators: HSPICE `runlvl`
  and Spectre `errpreset` are different options unless `option_map`
  pairs them. A side read from a SPEF file has no settings: when either
  side is SPEF, settings are not compared and the summary says why.
- **REQ-CMP-104** The definitions of a
  [cumulative option](#cumulative-options) MUST be compared one by one,
  in reading order, each pair or lone definition giving its own settings
  row. Equal commands are paired along a longest common subsequence of
  the two lists (a common subsequence when the lists, without their
  common start and end, exceed about 4 million pairs); between them,
  commands with the same first word are paired in order as a
  `mismatch`, and the others are `a-only` or `b-only`. A command that
  moved is therefore reported, as order can matter to the simulator.
  Commands compare as text, runs of white space counting as one space.
- Library parameters ([global parameters](#global-parameters)) are
  paired only with `compare_library_params = true`. One exception: a
  global parameter that is a setting on one side and only a library
  parameter on the other is paired with that library definition (the
  row has `library` set), so that moving a parameter between the
  netlist and the PDK is compared by value, not reported as `a-only` or
  `b-only`. A PDK change is
  usually seen elsewhere: in the include tree (another section or file)
  and through the devices whose models change
  ([REQ-CMP-090](model-libraries.md#model-cards-in-netlist-comparisons)).
- Library mode has its own [section parameters](model-libraries.md#section-parameters);
  settings rows are netlist mode only.

### Comparing values

- **REQ-CMP-101** Two effective values MUST be compared as follows:
  numbers with the parameter tolerance (`tolerance`, `tolerance_per_param`
  and `abs_tolerance_per_param` by setting name, [REQ-CMP-050](parameter-diff.md#numeric-comparison));
  global parameter expressions by value when both evaluate, otherwise as
  [expressions that cannot be evaluated](parameter-diff.md#expressions-that-cannot-be-evaluated);
  flags by presence; other values (names, strings, lists) as text,
  without case in the SPICE family and with surrounding quotes removed.
  A flag on one side and `name=1` on the other are equal; `name=0` is
  not a flag.
- Option values are not evaluated against parameters: an option written
  as an expression compares as text unless it is a literal on both sides.

### Statuses

| Status | Condition |
| --- | --- |
| `identical` | Both sides define the setting and the values are equal. |
| `mismatch` | Both sides define it and the values differ. |
| `a-only` / `b-only` | Only one side defines it. |
| `waived` | Not `identical` and covered by a valid waiver; the underlying status is kept. |

- A setting only defined on one side is a difference even when the
  simulator default equals the other side's value: nvn does not know
  simulator defaults.
- `ignore_options` (list of globs, default empty) and `ignore_global_params`
  (list of globs, default empty) remove settings from the comparison;
  they are still listed with `ignored = true`. The built-in preset
  *Schematic vs post-layout* sets `ignore_options = ["post", "probe",
  "list", "node", "ingold", "numdgt", "measform", "search"]`, output and
  include options that differ between a test bench and an extraction.
- **REQ-CMP-102** An unwaived settings row that is not `identical` (and
  not ignored) MUST make `nvn compare --fail-on any` (the default) exit
  with 1, like a parameter mismatch; `--fail-on topology` and `never`
  ignore it. Settings rows MUST NOT change the topology verdict, the
  device statuses or the device `differences` count: the summary
  reports them on their own (`settings`: `compared` and `reason`,
  `rows`, then `identical`, `mismatch`, `a_only`, `b_only`, `waived`
  counted without ignored rows, `ignored`, and `differences` (the rows
  that fail `--fail-on any`) split into `options` and `params`). To accept a known difference, waive
  the row, ignore the setting (`ignore_options`, `ignore_global_params`)
  or turn the comparison off (`compare_settings = false`).
- Changing `tolerance`, `ignore_options`, `ignore_global_params` or
  waivers re-classifies settings rows without
  re-matching ([pipeline](pipeline.md#re-evaluation-without-re-matching));
  `option_map`, `compare_settings` and `compare_library_params`
  invalidate the result.

### Settings row

| Field | Meaning |
| --- | --- |
| `id` | Row index, stable for identical inputs and options. |
| `kind` | `option` or `param`. |
| `name_a`, `name_b` | Name as written on each side (empty on the missing side). |
| `value_a`, `value_b` | Effective values: `raw` (as written) and `num` when numeric, the members of a [value](../parsing/intermediate-representation.md#implementation-notes-m2); left out for a flag. |
| `flag_a`, `flag_b` | The setting is a flag on that side. |
| `delta` | Relative difference when both are numeric, as for device parameters. |
| `status`, `underlying_status`, `waived`, `waived_by`, `ignored` | As above. |
| `loc_a`, `loc_b`, `origin_a`, `origin_b` | Effective definition of each side. |
| `overridden_a`, `overridden_b` | Number of overridden definitions per side (the definitions themselves are in the detail). |
| `dialect_a`, `dialect_b`, `statement_a`, `statement_b` | Dialect and Spectre statement name of the effective definitions. |
| `library` | A global parameter whose effective definition is in a model library file on a side (only with `compare_library_params`). |

Rows are ordered by kind (options first), then by key of the A name, then
B-only rows by key of the B name. The rows of a cumulative option are in
reading order, its B-only rows at their place among them.

### Determinism and parallelism

- **REQ-CMP-103** Settings rows MUST be identical for identical inputs and
  options whatever the number of workers ([REQ-CMP-001](pipeline.md#determinism)).
  Their number follows the statements, not the devices, so the
  comparison runs on one worker after matching; reading stays parallel
  (above).

## Waivers

A settings row is waived by a target of kind `option` or `param`
([waivers](waivers.md#settings-targets)):

```toml
[[waiver]]
target = { kind = "option", a = "reltol" }
reason = "Extraction deck uses the signoff accuracy"
```

## Outputs

- `nvn compare` text summary: a line `Settings  N differ (options: K,
  parameters: P)` or `Settings  identical (N compared)`, and the first
  `--max-differences` differing settings as `option reltol: 1e-3 → 1e-4
  (top.cir:4 / pex.scs:2)`; see [CLI](../cli/nvn-command.md#batch-mode-nvn-compare).
- JSON: a `settings` list of settings rows and the `settings` summary;
  CSV: `settings.csv`; HTML report: a *Settings* section. See
  [exports](../reports/exports.md#settings).
- `nvn query RESULT settings [QUERY]` and the `settings` view of the
  [query language](../filtering/query-language.md#fields--settings-view).
- UI: the *Options* tab of the results shell ([Options screen](../ui/screens/options.md)).
- `nvn mcp`: the `parse` tool lists the settings of one netlist; the
  `compare` and `query` tools reach the rows above
  ([MCP server](../cli/nvn-command.md#mcp-server-nvn-mcp)).

## Changes to existing outputs

Implementing this spec changes outputs that exist today; each step
updates its golden files and the release note lists the changes:

- Step 2 (parser): the IR JSON (`nvn parse --json`) gains `option_defs`;
  `.temp` is no longer counted among the ignored statements of
  `stats` (it is the option `temp`); `PAR-I-OVERRIDDEN` appears on
  netlists that define an option or a global parameter twice with
  different values. `scale`, `scalm` and `search` keep their effect.
- Step 3 (`nvn parse`): the report and the parse summary gain the
  settings counts.
- Step 4 (comparison): the result JSON gains `settings` and the
  summary `settings`, the text summary the settings line, and
  **`nvn compare` exits with 1 when options or global parameters
  differ** (unwaived, not ignored), where 1.5 exited with 0
  (REQ-CMP-102).

## Not in this version

- Simulator defaults (comparing `reltol` given on one side with the
  default of the simulator on the other).
- Translating options between simulators (an equivalence table such as
  HSPICE `runlvl` ↔ Spectre `errpreset`): `option_map` pairs names, never
  values.
- Analyses (`.tran`, `.ac`, Spectre `tran`), `.ic`, `.nodeset`, `.save`
  and `.measure`, still counted and ignored; Spectre `set` statements
  (options changed between analyses).
- Subcircuit parameter defaults as settings rows.
