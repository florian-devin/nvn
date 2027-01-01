# Screen: Options tab

> Status: Draft
> Related: [options and parameters](../../comparison/options-and-parameters.md), [results shell](results-shell.md),
> [source view](source.md), [waivers](../../comparison/waivers.md)
> Design reference: not designed; follows the Subcircuits and Net mapping tabs.

Shows the simulator options and global parameters of both sides and how
they differ ([options and parameters](../../comparison/options-and-parameters.md)).

- **REQ-UI-024** In netlist mode the results shell MUST show an
  *Options* tab listing the settings rows of the run, with their status,
  and open the effective definition of each side in the source view.

## Layout

- Two groups, *Simulator options* then *Global parameters*, each with a
  count of differences in its header.
- Columns: Status badge (`≠ Value`, `A only`, `B only`, `Waived`, none
  for identical) · Name (mono; `A name → B name` when `option_map`
  paired different names) · A value (mono, `flag` in a muted pill) ·
  B value · Δ (numeric values only) · A location · B location. A value
  with overridden definitions shows a `+N` marker whose tooltip lists
  them.
- Ignored settings are shown struck through, with the reason in a
  tooltip (`ignore_options`, preset).
- By default only rows that are not `identical` are shown; *Show
  identical* shows every row. When the two sides have no settings, the
  tab shows "No simulator options or global parameters on either side".
- When settings are not compared (`compare_settings = false`, a SPEF
  side), the tab shows the reason instead of the table.

## Interaction

- `QueryBox` with the [settings fields](../../filtering/query-language.md#fields--settings-view).
- Selecting a row opens a detail panel: every definition of each side
  in reading order (value, location, statement, dialect), the effective
  one marked (only the row's own definition for a
  [cumulative option](../../comparison/options-and-parameters.md#cumulative-options),
  which has one row per definition), and *Mark as expected* ([waivers](../../comparison/waivers.md#settings-targets)).
  A location opens the side-by-side source view at that line.
- *Export report → CSV (current view)* on this tab gives `settings.csv`:
  every settings row of the run, identical and ignored rows included.

## Tab and count

The tab is the fifth result tab, before *Side-by-side source*; its count
is the number of unwaived settings rows that are not `identical`, shown
in the warning tone: they fail `nvn compare --fail-on any` but never
change the topology verdict. The run line meta text adds
"· N settings differ" when the count is not zero. Keys
`1`–`6` follow the tabs shown. In library mode the tab is hidden.
