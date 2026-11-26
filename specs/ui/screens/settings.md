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
