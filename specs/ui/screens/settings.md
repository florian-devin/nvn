# Screen: Settings dialog

> Status: Draft
> Related: [presets and config](../../config/presets-and-config.md)
> Design reference: the *Settings* icon button in the header; dialog not designed.

A `Dialog` with a section list on the left and the section content on the
right. Changes are saved to the user config file immediately
(`~/.config/nvn/config.toml`).

| Section | Content |
| --- | --- |
| General | Default preset; page size (50/100/250); idle timeout; open results automatically after compare; workers (`Auto` or a number, applied to the next job). |
| Include paths | Common search directories and per-side directories (ordered list, add/remove/reorder); environment variable hints. |
| Netlist rules | Device type rules (regex → kind), parasitic rules, black-box cells, ground aliases, `duplicate_subckt` policy, title-line rule, model-library mode and globs. |
| Saved filters | List per view: rename, edit query (validated), delete, restore built-ins. |
| Presets | List of user presets: rename, duplicate, delete, export to file, import from file. |
| Waivers | Current waiver file path; *Open another file…*; count of applied / stale waivers. |
| About | Version, build date, resources in use ("16 workers — LSF job 812345: 16 slots on cmp042", memory limit and its source, RES-… notes), config directory path, link to the third-party notices (`/THIRD_PARTY_NOTICES.md`), *Quit nvn* (asks for confirmation inline, then the tab shows "nvn has stopped."). |

M1 implements the About section only; the others arrive with the features
they configure.

## Implementation notes (M7)

- Sections: *General* (default preset, rows per page 50/100/250 applied
  at once to every table, idle timeout applied from the next start),
  *Saved filters* (per view: edit the name and the query, *Save*,
  *Delete* confirmed inline; *Restore built-in filters*), *Presets* (user
  presets: rename, delete confirmed inline; the default preset follows
  a rename and returns to the built-in default when its preset is
  deleted), *Waivers* (the file of the latest result and the counts;
  the waivers panel of the results screen edits them) and *About*.
- Every change is written at once to the user config (`--config FILE`,
  else `~/.config/nvn/config.toml`, created when missing). The file is
  edited line by line: a top-level key is replaced on its line or added
  after `version`, the `[[saved_filter]]` blocks are rewritten at the end
  of the file, and comments and other keys are kept; a key whose value
  spans several lines is refused with a message.
- Not yet: *Include paths*, *Netlist rules*, workers, opening results
  automatically, and exporting or importing presets.
