# Includes and libraries

> Status: Draft
> Related: [sources](sources.md), [format detection](format-detection.md), [dialects](../parsing/dialects/),
> [diagnostics](../parsing/diagnostics.md)

Real netlists are spread over many files: a top netlist includes subcircuit
files, PDK model libraries and, for extractions, parasitic files. nvn MUST
read them all.

## Recognised statements

| Dialect | Statement | Meaning |
| --- | --- | --- |
| SPICE family | `.include path` / `.inc path` (any case; path quoted with `'` or `"` or bare) | Insert the whole file here. |
| SPICE family | `.lib path section` | Insert only `section` of `path`. |
| SPICE family | `.lib section` … `.endl [section]` | Defines a section (inside a library file). |
| Eldo | `.lib path` (no section) | Insert the whole file, unless a matching `.endl` follows: `.lib tt` … `.endl` defines a section. In the other SPICE dialects a single quoted argument (`.lib 'file'`) is also read as a file; a single bare name defines a section. |
| HSPICE | `.option search='dir'` / `.options search=dir` | Adds an include search directory. |
| Spectre | `include "path"` | Insert the whole file. |
| Spectre | `include "path" section=name` | Insert only `section name` of the library in `path`. |
| Spectre | `library name` … `section name` … `endsection` … `endlibrary` | Defines sections. |
| Spectre | `ahdl_include "path"` | Recorded in the include tree; not parsed (Verilog-A); diagnostic `INC-I-AHDL`. |
| Spectre | `simulator lang=spice` then `.include …` | SPICE statements inside Spectre files are supported. |

- **REQ-INC-001** All statements above MUST be supported, at top level and
  inside subcircuit bodies (included content then belongs to that subcircuit).
- A file read whole (entry file, `.include`) skips the section definitions
  it contains: they are only read when selected.
- **REQ-INC-002** Sections MUST be selected exactly: only the statements
  between `.lib name`/`.endl` (or `section name`/`endsection`) are read,
  including nested `.lib`/`include` calls made from inside the section.
  Section names are case-insensitive in the SPICE family and case-sensitive in
  Spectre. A missing section raises `INC-E-NO-SECTION`.

## Path expansion

- Quotes are removed; the remaining text is the path.
- **REQ-INC-003** `$VAR` and `${VAR}` MUST be expanded from the environment of
  the nvn process; `~` and `~user` at the start are expanded to home
  directories. An undefined variable raises `INC-E-UNDEFINED-ENV` and the
  include is unresolved.
- URLs are never fetched (`INC-E-NOT-A-FILE`).

## Resolution order

- **REQ-INC-004** An absolute path is used as is. A relative path is tried, in
  order, against:
  1. the directory of the **including file**;
  2. the directory of the side's **first entry file**;
  3. nvn's **current working directory** (not for uploaded inputs);
  4. search directories declared in the netlist (`.option search`), in order
     of declaration;
  5. user search directories: side-specific (`--include-path-a/-b`, UI), then
     common (`-I`, UI), then `NVN_INCLUDE_PATH`, then the config file.

  The first existing regular file wins.
- **REQ-INC-005** If a relative path resolves to **different** files under two
  of these rules, diagnostic `INC-W-AMBIGUOUS` lists both and states which one
  was used.
- The include tree records, for every file, its absolute path and the rule
  that resolved it.

## Failure handling

| Situation | Diagnostic | Default behaviour | With `--strict` |
| --- | --- | --- | --- |
| File not found | `INC-E-NOT-FOUND` | Skip the statement, continue. | Fatal. |
| Section not found | `INC-E-NO-SECTION` | Skip, continue. | Fatal. |
| Include cycle (A → B → A, same file and section) | `INC-E-CYCLE` | Skip the cyclic include. A library section including another section of its own file (`.lib 'top.lib' common` inside `.lib tt`) is not a cycle. | Fatal. |
| Depth > 64 (configurable) | `INC-E-DEPTH` | Skip deeper includes. | Fatal. |
| Same file + section included again | `INC-I-DUPLICATE` | Read once (include guard). | Same. |
| Not a regular file (FIFO, device, socket) | `INC-E-NOT-A-FILE` | Skip. | Fatal. |
| Encrypted block (`.prot`/`.unprot`, `pragma protect`) | `INC-W-ENCRYPTED` | Skip the block (in library mode, hash its bytes, [REQ-CMP-088](../comparison/model-libraries.md#encrypted-blocks-and-verilog-a)). | Same. |

- **REQ-INC-006** A missing include MUST NOT prevent loading. Its consequences
  are explicit: subcircuits it would have defined become **black boxes**
  (`PAR-W-UNDEFINED-SUBCKT`) and models it would have defined get their type
  from naming rules ([device classification](../parsing/device-classification.md)).
- With `include_once = false` a file read again gives new, independent
  copies of its elements.
- The include guard is on by default (`include_once = true`); turning it off
  re-reads files like a simulator would, which only matters for netlists that
  rely on re-definition.

## Model libraries

PDK model libraries can be very large and are not needed in full: nvn only
needs model **names and types** and the **interface** of macro-model
subcircuits.

- **REQ-INC-007** The option `model_libraries` selects how files matched by
  the globs in `model_library_globs` (and every file reached through
  `.lib path section`, and the files they include) are read:
  - `declarations` (default) — read `.model name type` lines and `.subckt`
    headers only; subcircuit bodies are skipped and those subcircuits are
    black boxes;
  - `full` — parse like any other file;
  - `skip` — do not open them (diagnostic `INC-I-SKIPPED`).
- The include tree marks such files as *declarations only* or *skipped*.
- In a [library comparison](../comparison/model-libraries.md#reading-a-library-side)
  every section of the entry files is read, in full, whatever
  `model_libraries` says.

## The include tree

Each side exposes an include tree (UI, `nvn parse --tree`, JSON export):

```
sram_ctrl_rev12.cir            eldo     412 KB  entry
├── cells/sense_amp.inc        eldo      38 KB  included (including file dir)
├── $PDK/models/eldo/top.lib   eldo     2.1 MB  declarations only, section tt
│   └── …/nch_svt.mdl          eldo     640 KB  declarations only
└── cells/io_pad.inc           —           —    NOT FOUND
```

- **REQ-INC-008** The UI MUST show the include tree of each side with status
  per file, and offer for a missing include: *Add search path…*, *Locate
  file…* and *Ignore*. Choosing a fix re-resolves and re-parses only what is
  needed.
