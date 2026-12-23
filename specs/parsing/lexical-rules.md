# Lexical rules

> Status: Draft
> Related: [dialects](dialects/), [values](values-units-expressions.md), [diagnostics](diagnostics.md)

The lexer turns physical lines into **statements** (logical lines) and
statements into **tokens**. Rules differ between the SPICE family and Spectre;
dialect files list their specific deviations.

## SPICE family (spice, hspice, eldo, cdl, dspf)

### Title line

Classic SPICE treats the first line of the input as a title. Netlists that are
meant to be included usually have none.

- **REQ-PAR-010** Option `title_line` = `auto` (default), `always`, `never`
  applies to entry files of dialects `spice`, `hspice` and `eldo`. In `auto`,
  the first line is a title when it is not blank, not a comment, not a dot
  statement, and does not parse as a valid element. When a line is consumed as
  a title, diagnostic `LEX-I-TITLE` records it.
  For this rule, a line with continuation lines is never a title, and some
  elements never count as valid: elements of kind `other` (`B`, `S`, `T`,
  `U`, `W`, …), `V` and `I` without a value, and `R`, `C`, `L` whose only
  value is a bare word. "Simple RC filter" and "Ring oscillator test bench"
  are therefore titles; "R1 a b 1k" is not.
- CDL and DSPF have no title line.

### Statements and continuation

- A line whose first non-blank character is `+` continues the previous
  statement; the `+` is removed and the rest is joined with a single space.
- Comment lines and blank lines between a statement and its continuation lines
  are allowed and ignored.
- A Spectre-style `\` ending a line that is followed by a `+` continuation is
  tolerated and removed (seen in the test corpus).
- Statement length is limited to 1 MiB (`LEX-E-LINE-TOO-LONG`).

### Comments

| Kind | Rule |
| --- | --- |
| Full-line | First non-blank character `*`. Exceptions: `*\|` in DSPF and `*.` directives in CDL are structured records handed to the dialect; in DSPF, the comment `* Instance Section` (any case) marks the instance section. |
| Inline | Per dialect: `$` (hspice, cdl, spice), `!` (eldo), `;` (spice). The character starts a comment only at the start of a line or when preceded by white space, and never inside quotes or braces. |

The rule "preceded by white space" keeps net names such as `vdd!` and
`net$1` intact. CDL `$` extensions (`$[model]`, `$SUB=…`) are recognised
before the inline-comment rule (see [CDL](dialects/cdl.md)).

### Tokens

- Separators: space, tab, and — in node lists — `(`, `)` and `,`.
- `=` binds a parameter name to a value; white space around `=` is allowed
  (`w = 1u`).
- `'…'`, `"…"` and balanced `{…}` are single tokens; they may contain spaces.
- After `=`, a value extends until the next top-level token that is followed
  by `=` (a new parameter), so unquoted expressions with spaces are tolerated.
- Keywords and names are **case-insensitive**; the original spelling is kept.

### Control statements

| Statement | Effect |
| --- | --- |
| `.end` | Stop reading the current file. |
| `.alter` | Stop reading the current file (`LEX-I-ALTER`); later variants are ignored. |
| `.control` … `.endc` | Skipped (ngspice scripts). |
| `.prot` / `.protect` … `.unprot` / `.unprotect` | Skipped (`INC-W-ENCRYPTED`). In a [library comparison](../comparison/model-libraries.md#encrypted-blocks-and-verilog-a) the content is still not parsed, but the bytes of the block are hashed (SHA-256) for its `encrypted` row. |
| `.if` / `.elseif` / `.else` / `.endif` | One branch is used ([conditional blocks](#conditional-blocks)). In a [library comparison](../comparison/model-libraries.md#reading-a-library-side) every branch is kept and the choice is made per section. |
| Analysis and output statements (`.tran`, `.ac`, `.dc`, `.op`, `.print`, `.plot`, `.probe`, `.meas`, `.ic`, `.nodeset`, `.temp`, `.save`, `.data` … `.enddata`) | Ignored; counted in `nvn parse` output. |

### Conditional blocks

`.if` / `.elseif` / `.else` / `.endif` and the Spectre
[`if` / `else`](dialects/spectre.md#conditional-statements) follow the same
rules (REQ-PAR-027):

- The branch used is the first one whose condition is true. A condition
  that cannot be evaluated counts as true and raises `LEX-W-CONDITION`.
- A condition outside a subcircuit, or that only names global parameters,
  is evaluated while reading, with the parameters known so far. The other
  branches are not read: the files they include are not needed.
- In a subcircuit, a condition that names a parameter of the cell (or of a
  cell that encloses it), or a name that is not defined, which an instance
  may set, has a value per instance. The parameters of the cell count
  wherever its file defines them, also after the condition; one that another
  file defines after it raises `LEX-W-CONDITION`. The functions that the
  cell defines count like its parameters. Every branch is read, and elaboration
  chooses for each instance, with its parameter values. A condition that
  cannot be evaluated is then reported once, whatever the number of
  instances.
- A `.param` in such a branch gives the parameter its value in the
  instances that take the branch; in the others it keeps the value it has
  without it. The conditions of the block use the value it has before the
  block, also through other parameters: with `w='k*1u'`, the block
  `.if (w<1u)` / `.param k=2` / `.endif` tests the first `w`. Limit: a
  condition that reaches the parameter through one defined after the block,
  through a function, or through an expression that an earlier branch
  replaced, can be a cycle, reported with `LEX-W-CONDITION`. The order in
  which a branch sets its parameters does not matter.
- Limit: a model, a function, a nested subcircuit, a global net, a
  connection or a `scale` option defined in such a branch is used by every
  instance, whatever its branch, and the last definition of a name wins.
  `PAR-W-CONDITION` is raised for each of them.
- The parasitic elements of such a branch are aggregated apart from those
  of the rest of the cell, over the nets that the rest gives, and count in
  the instances that take it. Limit: a parasitic resistor of a branch that
  joins two nodes that the rest of the cell, or another block, also connects
  is kept as a device, with `CMP-W-FOLD-MERGES-NETS`.
- A cell compared on its own (per-subcircuit mode, library comparison) uses
  its default parameters. When branches are left out, `ELAB-W-CONDITION`
  says that they are not compared.

## Spectre

- **Comments**: `//` to end of line (outside quotes); a line whose first
  non-blank character is `*` is a comment.
- **Continuation**: a backslash `\` as the last non-blank character joins the
  next line (even a blank one, which then ends the statement). A line
  holding only `\` starts a statement continued on the next line, as the
  chunk alignment rule sees it. A line whose
  first non-blank character is `+` also continues the previous statement,
  as in PDK model files.
- **Case-sensitive** names and keywords.
- **Tokens**: white space separated; `(` `)` delimit node lists; `=` binds a
  parameter; a value extends with balanced `( ) [ ] { }` and quotes until the
  next top-level `name=` token.
- `{ … }` blocks of `statistics`, sweeps and similar are
  skipped as a whole unless the dialect spec says otherwise.
- **Language switch**: `simulator lang=spice` switches to the SPICE family
  rules (dialect `spice` unless the file was detected as another SPICE
  dialect) until `simulator lang=spectre`.
- **REQ-PAR-011** The language in effect at an `include` is the starting
  language of the included file, unless the included file's content decides:
  its own `simulator lang=` statement at the start, a DSPF marker, or a
  confident detection ([format detection](../input/format-detection.md),
  REQ-IN-011). At the end of the included file the including file's
  language is restored.

## Encoding and errors

- Bytes are read as UTF-8, falling back to Latin-1 per invalid sequence.
- A lexer error never stops the file: the faulty statement is reported
  (`LEX-E-…`) and skipped.
