# Format detection

> Status: Draft
> Related: [dialects](../parsing/dialects/), [sources](sources.md), [includes](includes-and-libraries.md)

## Supported formats and how they map to dialects

The requested formats overlap: some are full languages, some are variants,
and some are only file extensions. nvn models them as **two syntax families**
and **seven dialects** (plus SPEF, a parasitic format with its own parser):

| Requested / common name | What it really is | nvn dialect |
| --- | --- | --- |
| HSPICE | SPICE family, Synopsys extensions | `hspice` |
| Eldo | SPICE family, Siemens extensions | `eldo` |
| CDL | SPICE family subset for LVS, `*.` and `$` extensions | `cdl` |
| SPI (`.spi` files) | A file extension, not a dialect. Usually CDL (LVS/Calibre) or HSPICE-style SPICE (PEX output) | detected: `cdl` or `hspice` |
| ngspice / PSpice / generic SPICE | SPICE family baseline (`{}` expressions, `PARAMS:`) | `spice` |
| Spectre | Separate native syntax (case-sensitive), may embed SPICE sections | `spectre` |
| DSPF | SPICE syntax + `*\|` structured comments for parasitic nets | `dspf` |
| SPEF | Standard Parasitic Exchange Format (IEEE 1481): parasitic nets only, own syntax | `spef` |
| Calibre PEX / StarRC / Quantus output | Not a dialect: the extractor writes HSPICE, Eldo, Spectre or DSPF | detected from content |

The SPICE family (`spice`, `hspice`, `eldo`, `cdl`, `dspf`) shares one lexer
and parser with per-dialect flags; Spectre and SPEF have their own parsers. See
[dialects](../parsing/dialects/).

Out of scope for v1: Verilog, EDIF, Spectre `ahdl_include` bodies.

## Detection is per file

- **REQ-IN-010** The dialect MUST be determined **per file**, because one side
  may mix dialects (a Spectre top file including SPICE files, a PEX netlist
  including a DSPF file).
- **REQ-IN-011** A dialect forced by the user (`--dialect-a`, UI selector)
  applies to the entry files of that side. Included files keep automatic
  detection, except that they inherit the forced dialect when detection is
  not confident.

## Algorithm

For each file, detection reads the first 64 KiB (decompressed) and computes a
score per dialect:

1. **Decisive markers** (stop immediately):
   - a line starting with `*|DSPF` anywhere in the first 64 KiB → `dspf`
     (`*|RSPF` too: reduced SPF is then reported as unsupported);
   - `*SPEF` as the first statement (blank and `//` comment lines
     skipped) → `spef` ([SPEF](../parsing/dialects/spef.md));
   - a statement `simulator lang=spectre` before any SPICE statement →
     `spectre`; `simulator lang=spice` as the first statement → SPICE family
     (continue to choose which; Spectre markers later in the file do not
     count, and the result is *detected* even without other markers).
2. **Content markers** (each adds weight; see the table below).
3. **Extension hint** (small weight).
4. **Inheritance**: if the best score is below the confidence threshold, an
   included file inherits the dialect of the statement that included it.
5. **Default**: `spice` (generic), reported as *assumed*.

Markers (non-exhaustive; the full list lives in code next to each dialect and
is tested with fixtures):

| Dialect | Markers |
| --- | --- |
| `spectre` | `subckt name (` or `subckt name` without leading dot; `ends`; instance lines `name (nodes) master`; `parameters`; `include "…"`; `//` comments; `global 0`; `simulatorOptions`; `library`/`section` |
| `cdl` | `*.PININFO`, `*.CONNECT`, `*.GLOBAL`, `*.SCALE`, `*.EQUATION`; `$[model]` on R/C/D lines; ` / ` before the cell name on `X` lines; `$SUB=`, `$.MODEL=`, `$W=`, `$L=`. With `$[model]`, `$SUB=` or `$.MODEL=`, `$` comments and quoted expressions, which CDL also has, do not count for `hspice` |
| `eldo` | `!` comments at the start of a line or preceded by white space, outside quotes, braces and comments (one is enough in a file without a mark of Spectre, where `!` is an operator); `.connect`; `.addlib`; `PARAM:` in `.subckt`; Eldo-only commands (`.extract`, `.defmac`, `.setbus`, `.sigbus`, `.chrent`) |
| `hspice` | `$` inline comments; `.option`/`.options` with HSPICE-only options (`post`, `probe`, `ingold`, `search`); `.alter`; `.prot`/`.unprot`; `.hdl`; `.lib 'file' section`; quoted expressions `'…'` |
| `spice` | `{…}` expressions; `.control`/`.endc`; `PARAMS:`; `.func` |
| any | Tool banners in leading comments (`HSPICE`, `ELDO`, `SPECTRE`, `CDL`, `CALIBRE`, `STAR-RC`, `QUANTUS`, `FORMAT:`) add weight to the named dialect |

### Extensions

| Extensions | Hint |
| --- | --- |
| `.scs`, `.spectre` | `spectre` |
| `.dspf`, `.spf` | `dspf` |
| `.spef` | `spef` |
| `.cdl`, `.spi` | `cdl` (weak), `hspice` second |
| `.sp`, `.hsp`, `.spice` | `hspice` / `spice` |
| `.cir`, `.ckt`, `.net`, `.netlist` | SPICE family, no preference |
| `.inc`, `.lib`, `.mod`, `.l`, `.pex`, `.pxi` | inherit from the including file |

All hints apply to the name with a trailing `.gz` removed, so
`cell.dspf.gz` and `cell.spef.gz` get the hints of `.dspf` and `.spef`. Calibre PEX
outputs such as `cell.pex.netlist`, `cell.pex.netlist.pex` and
`cell.pex.netlist.CELL.pxi` are recognised as SPICE family files.

- A file of a folder entry path without a known extension is a candidate
  when its head is *detected* as a netlist with a score of at least the
  confidence threshold ([sources](sources.md#folders)).

## Reporting

- **REQ-IN-012** Each file records its dialect and a confidence:
  `forced`, `detected` (decisive marker or clear score margin) or `assumed`
  (default or inheritance). The side summary shows the main file's dialect as
  e.g. *Eldo · detected*; *assumed* is shown in the warning colour with a
  selector to override.
- Changing the dialect of a side re-parses that side.
- `nvn parse` prints the dialect, confidence and the top three scores of every
  file to help debug detection.
