# Input sources: files, folders, uploads

> Status: Draft
> Related: [format detection](format-detection.md), [includes](includes-and-libraries.md),
> [CLI](../cli/nvn-command.md), [Load screen](../ui/screens/load-and-configure.md)

Each side (A and B) is loaded from one or more **entry paths**. An entry path
is a file or a folder. Included files are found from there
([includes](includes-and-libraries.md)).

## Ways to provide inputs

| Way | Where | Include resolution |
| --- | --- | --- |
| Command-line paths | `nvn A B`, `-a`, `-b` | On the real file system. |
| Path field + file browser | Load screen, *Browse…* | On the real file system. |
| Drag and drop of files or a folder | Load screen | Inside the uploaded set first, then the real file system. |
| Paste netlist text | Load screen, *paste netlist text* | Relative to nvn's working directory and search paths. |

- **REQ-IN-001** Every way MUST accept both single files and folders (drag and
  drop of folders uses the browser directory-entry API; the file browser
  allows selecting a folder).
- **REQ-IN-002** The server-side path field and file browser are the
  preferred way in the UI because includes then resolve exactly as on disk.
  The file browser lists directories and files the user can read, with
  autocompletion of typed paths, and remembers the last 20 used paths.

## Files

- Any readable regular file is accepted, whatever its extension.
- **REQ-IN-003** Files ending in `.gz` MUST be decompressed transparently
  (extraction outputs are often gzipped). The dialect is detected on the
  decompressed content and the extension before `.gz`. Decompression is a
  single stream; parsing of the decompressed chunks is still parallel
  ([chunked parsing](../parsing/chunked-parsing.md#compressed-files)).
- Files of any size are accepted, up to 100 GB and beyond; they are never
  loaded whole into memory.
- Text encoding: UTF-8 or Latin-1 (bytes ≥ 0x80 outside valid UTF-8 are read
  as Latin-1). Line endings LF or CRLF. A NUL byte in the first 8 KiB marks the
  file as binary → diagnostic `IN-E-BINARY`, file ignored.

## Folders

- **REQ-IN-004** When an entry path is a folder, nvn MUST discover entry files
  with this algorithm:
  1. **List** regular files in the folder (sub-folders only with
     `--recursive` / the *Include sub-folders* checkbox). Hidden files and
     folders are skipped. Symbolic links are followed with loop detection.
  2. **Select candidates**: files with a known netlist extension
     ([format detection](format-detection.md#extensions)), plus files without
     extension or with an unknown extension whose first 64 KiB sniff as a
     netlist (for example Virtuoso's extension-less `netlist` file).
  3. **Pre-scan** candidates for include statements (fast scan, no full
     parse) and build the include graph between them.
  4. **Roots** = candidates not included by another candidate.
  5. If there is **one root**, it is the entry file.
  6. If there are **several roots**, all roots become entry files, in natural
     sort order, and diagnostic `IN-W-MULTI-ROOT` lists them. The UI shows the
     list with checkboxes so the user can deselect files.
- Candidates that are reached through includes are loaded as included files,
  not as entry files.
- Implementation notes (M3): the file checks (head sniffing) and the
  pre-scans run in parallel on the workers; the include graph is built in
  natural order, so the result does not depend on the number of workers.
  Two paths to the same file (symbolic links) give one candidate, the
  first in natural order; the others are ignored as "same file as …". The
  pre-scan looks only at the start of each line, so a very long line does
  not stop it; it reads at most the first 64 MiB of
  each candidate and recognises `.include`, `.inc`, `.lib` with a section
  or a quoted path, and Spectre `include`; paths are expanded and resolved
  like includes ([includes](includes-and-libraries.md)). Files reached only
  through an include cycle get the first of them (natural order) as a root.
  Ignored files are listed with their reason (not a netlist, binary file,
  folder without `--recursive`, not readable) and `IN-I-IGNORED`; a folder
  without any netlist is `IN-E-NOT-FOUND`. The result is `folders` in
  `nvn parse --json` and printed before the include tree.
- The folder discovery result (entry, included, ignored — with reason) is
  shown in the include tree of the side.

## Several entry files on one side

- Entry files are read in order (command-line order, then natural sort within
  a folder) as if concatenated: definitions from all files are visible to all.
- **REQ-IN-005** A subcircuit defined more than once with identical content is
  kept once silently; with different content, diagnostic
  `PAR-W-DUP-SUBCKT` is raised and the rule `duplicate_subckt`
  (`last` default, `first`, `error`) decides
  ([presets and config](../config/presets-and-config.md)).
- `.end` ends the current entry file only.

## Uploads

- Uploaded files form a virtual tree rooted at the upload root, preserving the
  relative paths of a dropped folder.
- Uploaded content is kept in memory up to a size limit, then spilled to the
  private temporary directory ([security](../architecture/security.md)).
- Absolute include paths in uploaded files are resolved on the real file
  system when readable.

## Side operations

| Operation | Behaviour |
| --- | --- |
| **Replace** | Unload the side and pick new inputs. The other side is kept. |
| **Swap A and B** | Exchange sides, including their dialect and top-cell choices. The previous result is invalidated. |
| **Reload** | Triggered by *Re-run*: files whose size or modification time changed since loading are parsed again before comparing. |

## Parameters

Netlists are often given without the parameter values of their test
bench (`C1 a b '1p*number'` with `number` defined elsewhere). The Load
screen has a *Parameters* box for both sides (in the options card) and one
per side (in each side card).

- **REQ-IN-013** The text of the *Parameters* boxes MUST be read before the
  side's netlist, as if written at the start of its entry files: first the
  text for both sides, then the side's own text (its definitions win), then
  the netlist, whose own definitions still win over the boxes. A line made
  only of `name = value` assignments gets `.param` in front of it
  (`number = 1` is enough), or `parameters` when the side's dialect is
  forced to Spectre; other lines are netlist statements as written
  (`.param`, `.option scale`, `.global`, Spectre `parameters`).
- The text is written to a file of the private temporary directory
  (`parameters-<side>-<n>.sp`), shown in the include tree with the resolution
  `prelude` and shown in the source view; it is not an entry file (the
  entry file stem, the side summary — files, size, dialects — and the
  result's `entry` flags ignore it), and a side still needs an entry file
  (a folder without netlist is `IN-E-NOT-FOUND`). Each new text writes a
  new file, so that an earlier comparison keeps the text it was read with;
  reading the side again with the same text reuses it. Without a private
  temporary directory, the files go to a directory of their own, removed
  when nvn stops. Read in the SPICE family (or Spectre when forced), a
  prelude also defines the parameters of a Spectre netlist.
- Changing a box reads the affected loaded sides again (the box for both
  sides: `PUT /prelude`; a side's box: `PATCH /sides/{a|b}` with
  `prelude`). The texts last for the session; on the command line, `-D`,
  `--define-a` and `--define-b` play the same role (they override the
  netlist's definitions instead).

## Side summary

After loading, each side shows (see the Load screen):

- main entry file name (full path on hover), total size of all files,
  load time ("loaded 2 min ago");
- dialect of the main entry file with *detected* or *assumed* and a selector
  to override;
- counts: devices (after flattening of the selected top cell), nets,
  subcircuits; for a flat netlist: "1 subcircuit (flat)";
- number of files and includes, with missing includes highlighted;
- top-cell selector;
- diagnostics count by severity, opening the diagnostics drawer.
