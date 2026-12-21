# Screen: Load & configure

> Status: Draft
> Related: [input sources](../../input/sources.md), [includes](../../input/includes-and-libraries.md),
> [presets](../../config/presets-and-config.md), [components](../components.md)
> Design reference: artboard "1 · Load & options"

Step 1 of the flow. The user loads A and B, checks what was parsed, adjusts
options and starts the comparison.

## Layout (top to bottom)

1. `AppHeader` — step 1 active; step 2 *Results* is a link when a result
   exists, disabled otherwise. Right: *Docs* (opens the embedded user guide at
   `/docs` in a new tab) and a *Settings* icon button.
2. **Title block** — H1 "Compare two SPICE netlists"; lead text "Devices are
   matched by connectivity and parameters, starting from the names both
   sides share. Load two
   files or folders in any supported dialect — the format is detected
   automatically." Right: dialect chips **HSPICE**, **Eldo**, **Spectre**,
   **CDL / SPI**, **DSPF**, **SPICE**. (The design showed *Calibre PEX* and
   *ngspice*; they are covered by the detected dialects and listed in the
   chips' tooltips.)
3. **Side cards** A (*Reference*) and B (*Candidate*) side by side.
4. **Drop hint** — dashed bar: "Drop files or folders anywhere, or paste
   netlist text. Includes (`.include`, `.lib`, `include`) are resolved relative
   to each file, then from the search paths." *paste netlist text* and *search
   paths* are links.
5. **Comparison options** card.
6. **Footer bar** — status text, *Save as preset*, primary *Compare
   netlists →*.

## Side card states

| State | Content |
| --- | --- |
| Empty | Side badge and role; a `DropZone` "Drop a netlist file or folder" (not in the embedded window, REQ-UI-023); `PathField` with *Browse…*; link *paste netlist text*. |
| Loading | `FileRow` with the entry name; `JobProgress` (stage, files parsed / total, throughput); *Cancel*. |
| Loaded | Header with *Replace* (and on B the *Swap A and B* icon button). `FileRow`: name, "412 KB · 3 files · loaded just now", `DialectBadge` "Eldo · detected". Stats: devices / nets / subcircuits ("1 subcircuit (flat)" for flat netlists). Line "3 files · 1 include missing" opening the include tree; line "2 warnings" opening diagnostics. *Top cell* select; on a side without a top cell (REQ-CMP-022) its automatic entry reads "None: every cell compared by name (N not instantiated)", and the options card says that every subcircuit is compared with the one of the same name (the per-subcircuit flat-side reason is then not shown). *Parameters of A/B* box (REQ-IN-013). Link *Browse devices*. |
| Error | Danger callout with the message, `file:line` and actions (*Replace*, *Show diagnostics*). |

- The include tree opens in a drawer with the `IncludeTree` component and the
  actions for missing includes (*Add search path…*, *Locate file…*,
  *Ignore*) — [includes](../../input/includes-and-libraries.md#the-include-tree).
- Dropping on the page outside a card fills A if empty, else B if empty, else
  asks which side to replace.
- A folder with several root files shows an *Entry files* list with
  checkboxes in the card ([sources](../../input/sources.md#folders)).

## Comparison options

Header: "Comparison options" and *Preset* select (built-in and user presets;
"(modified)" appended when values differ from the preset).

Three columns, as in the design:

| Column | Control | Option key |
| --- | --- | --- |
| **Matching** | Switch *Ignore instance names* — "Pair devices by type, model, nets and parameters" | `ignore_instance_names` |
| | Switch *Match model names* — "Off: devices of different models (nch → nch_lvt) pair and the model shows as changed" *(added)* | `match_model` |
| | Chips *Hierarchy separators* with *+ Add* (suggests `.` `/` `_` `:` `\|` `$`) — "Each one reads as “.” in device and net names: add _ to pair XI289.XXM12 with XI289_XXM12." *(added)* | `path_separators` |
| | Segmented *Net names*: Exact / Ports only / Fully auto, with a hint that changes with the choice (Ports only: "Ports and globals anchor the match; internal nets are mapped by graph isomorphism.") | `net_names` |
| | Segmented *Hierarchy*: Flatten both / Per subcircuit (disabled with a reason when a side is flat) | `hierarchy` |
| **Reduction** | Switch *Fold parasitic sub-nodes* — "Short parasitic R networks into their nets" *(added)* | `parasitic_resistors` |
| | Switch *Merge capacitors per net pair* — "Parallel caps between the same two nets are summed" | `merge_caps` |
| | Switch *Merge parallel MOS* — "Same nets and L → one device, W·m·nf summed" | `merge_parallel_mos` |
| | Switch *Merge series resistors* — "Collapse R chains through 2-pin internal nets" | `merge_series_r` |
| | Switch *Merge series MOS stacks* — "Same gate and W in series → one device, L summed" *(added)* | `merge_series_mos` |
| | *Drop caps below* `UnitInput` (fF) | `min_cap` |
| **Parameters** | *Relative tolerance* `UnitInput` (%) | `tolerance` |
| | *Ignored parameters*: removable chips + *+ Add* (completion from parameter names found in A and B) | `ignore_params` |
| | Note: "Units and dialect aliases are normalised first (`W=0.42u` ≡ `w=420n`)." | — |

### Advanced section

Below the columns, a collapsed **Advanced** section *(added)* gives access to
every other [comparison option](../../config/presets-and-config.md#comparison-options).

- **REQ-UI-025** Every comparison option MUST have a control on the Load
  screen: in the columns above, or in the Advanced section. An option added
  to the configuration without one fails a unit test.
- *Other options*, at the top, takes `KEY = VALUE` lines with the `--set`
  syntax. When the field loses focus, each valid line moves to the control of
  its option, with the note "Moved to its control: cap_tolerance", so that no
  line overrides a control out of sight. Comments, unknown keys and invalid
  values stay in the field.
- The controls are grouped by domain, in columns that fill the width: *What
  is compared*, *Matching*, *Names and ground*, *Reduction*, *MOS geometry*,
  *Parameters*, *Capacitance*, *Resistance*, *Simulator options and global
  parameters*, *Models and libraries*. An option with a control in the
  columns above is not repeated. In library mode the options of the hidden
  Matching and Reduction columns are listed here.
- The control follows the type of the option: switch (boolean), segmented
  control (choice), `UnitInput` (number, percentage), chips (list), text area
  with one `A = B` per line (pairs and tables). Each shows its option key and
  has the origin tooltip. A pairs field with an invalid line shows an error
  and keeps the previous value.
- *Capacitance tolerance* and *Resistance tolerance* have a checkbox *Same as
  Relative tolerance* (`same`).
- Choosing another preset keeps what was set by hand in the Advanced section
  (values other than those the previous preset gave), the exclude queries and
  the *Other options* lines; the controls in the columns take the preset's
  values. Manual device pairs stay unless the new preset has some.
- *Exclude from comparison* takes one query per line, validated as you type.

The netlist reading options (`[netlist]`: black-box cells, pin swaps, device
type rules…) are not comparison options and have no control here.

In library mode (two model libraries detected, or *Comparison
mode* set to *Libraries*), the title, side card statistics and options card change
as described in the [Models screen](models.md#load-screen-in-library-mode).

## Footer bar

| Situation | Status text | Primary action |
| --- | --- | --- |
| A or B missing | "Load netlist B to compare" | *Compare netlists* disabled |
| Parsing | "Parsing B… 7 of 12 files" | disabled |
| Both loaded with errors | "B has 1 missing include — compare anyway or fix it" | enabled |
| Ready | "Both netlists parsed · ready to compare" | *Compare netlists →* |
| Result up to date | "Results are up to date" | *View results →* |

- *Save as preset* opens a dialog (name, overwrite confirmation).
  The dialog also asks for an optional description and starts from the
  current preset's name and description when it is a user preset. A
  built-in preset name is refused as you type. Replacing an existing
  preset asks first (*Replace*). Once saved, the preset is selected and
  the footer shows where it was written. The file holds the options that
  differ from the built-in preset the current one is based on
  ([presets](../../config/presets-and-config.md#implementation-notes-m7)).
  The *Preset* select groups *Built-in* and *User presets*.
- `Ctrl+Enter` triggers the primary action; an option being typed is applied
  first.

## Implementation notes (M5)

- *Save as preset*, user presets and *Browse devices*: M7
  ([exploring one side](../../filtering/overview.md#exploring-one-side)). *Per subcircuit* is enabled since M6 unless a side is flat (its top
  cell instantiates no subcircuit); the reason names the flat side and is
  also shown under the control when the option is set.
- *Locate file…* adds, as a search path, the folder that makes the
  include resolve as written. The card shows the parasitic counts per
  rule and the memory pre-check warning.
- The dialect and top-cell selectors re-read the side; the footer stays
  visible at the bottom of the window.
