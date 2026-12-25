# Chunked parallel parsing

> Status: Draft
> Related: [lexical rules](lexical-rules.md), [parallelism](../architecture/parallelism-and-resources.md),
> [performance](../architecture/performance.md), [streaming reduction](../comparison/reduction.md#streaming-reduction)

A 100 GB extraction is often **one file**. Parsing files in parallel is not
enough: each large file is split into chunks that all workers parse at the
same time. The result MUST be identical to a sequential parse.

## Reading

- **REQ-PAR-050** Files are never loaded whole. They are read with positional
  reads (`pread`) in buffers of `chunk_size` bytes. Buffer memory is bounded
  by about `2 × workers × chunk_size`.
- `chunk_size` is a constant (16 MiB). It does not depend on the number of
  workers, so chunk boundaries — and therefore results — are the same on any
  machine. A hidden test-only flag can lower it to stress boundary handling.
- Files smaller than `chunk_size` are one chunk. All chunks of all files of
  both sides share the same work pool; large files are scheduled first.

## Phase 1 — Align chunk starts (parallel)

The nominal start of chunk *k* is `k × chunk_size`. Its real start moves
forward to the first **statement start** after that offset: the beginning of
a line that

- is not blank and not a comment line (any line starting with `*`, `//`, or
  an inline-comment character `$`, `;`, `!`);
- does not start with `+` (SPICE continuation);
- does not follow a line ending with `\` (Spectre continuation).

The rule is valid under both SPICE and Spectre lexical rules, so it does not
need to know the language in effect. Lines it rejects stay in the previous
chunk, where they are lexed exactly as in a sequential read: rejecting more
lines than necessary (CDL `*.` records, for instance, which may have
continuation lines) is always safe. The first chunk starts at offset 0. A
chunk ends where the next one starts. Each chunk worker aligns both ends of
its own chunk, so this phase needs no coordination.

## Phase 2 — Structure scan (parallel), then context (sequential)

Each worker scans its chunk for **structural events** only, with their
offsets:

| Event | Examples |
| --- | --- |
| Scope | `.subckt` / `.ends`, `subckt` / `ends`, `inline subckt` |
| Library | `.lib name` / `.endl`, `library` / `section` / `endsection` / `endlibrary` |
| Language | `simulator lang=…` |
| Conditional or skipped regions | `.prot` / `.unprot`, `.control` / `.endc`, `.if` … `.endif`, `.data` / `.enddata`, Spectre `{ … }` blocks, `.end`, `.alter` |
| DSPF | `*\|NET name`, start of the instance section |
| Includes | `.include`, `.inc`, `.lib file section`, `include`, `ahdl_include` |

A sequential pass over the event list (its size is proportional to the
number of structural statements, not to the file size) computes the
**context at the start of every chunk**: enclosing subcircuit, language,
library section being read or skipped, skipped-region state, current DSPF net
section, Spectre block depth. Include statements are scheduled as soon as they
are found, so included files are read in parallel with their parent.

## Phase 3 — Parse chunks (parallel)

Each worker parses its chunk with the context of its start and produces a
**partial result**:

> Implementation note (M2): for the SPICE family the structure scan and the
> parse are one pass. Each worker parses every statement of its chunk without
> context into an ordered list of **items**: runs of elements, and one item
> per structural statement (scopes, sections, regions, conditionals,
> includes, parameters, models, options). Diagnostics belong to the item that
> raised them. The ordered merge applies the context to the items: an element
> run is attached as a whole to the scope in effect, or dropped with its
> diagnostics when it is in a skipped region, an unselected section or a
> model library read for declarations. The merge is therefore proportional
> to the number of structural statements, as required. Locations are
> chunk-relative until the merge adds the line count of the previous chunks.

- designed elements, definitions, models, parameters and options, attached to
  their scope, with source locations;
- parasitic aggregates ([streaming reduction](../comparison/reduction.md#streaming-reduction));
- node references it could not resolve locally (deferred resolution);
- diagnostics;
- line checkpoints (below).

## Phase 4 — Merge (ordered)

- **REQ-PAR-051** Partial results are merged in **file order, then chunk
  order**, and an included file's results are spliced at its include
  statement. Order-dependent rules (duplicate subcircuits, `.end`, section
  selection) therefore behave exactly as in a sequential parse.
- Deferred node references are resolved once every chunk of the side is
  merged. So are the decisions that need definitions from anywhere on the
  side: value or model for R/C/L, expression evaluation, device kinds and
  instance checks. They run in parallel over fixed shards of 4,096 elements;
  shard results are appended in shard order.
- With several workers, files named by include statements are parsed in the
  background as soon as their parent is parsed (outside regions and sections
  that are not read). This only fills a cache: the merge resolves every
  include again, so prefetching never changes the result.
- **REQ-PAR-052** Parsing a file with any chunk size MUST give the same IR as
  parsing it as a single chunk. The parser golden tests run twice: with the
  normal chunk size and with a 64-byte chunk size.

## Implementation notes (M3)

- The context a chunk depends on is small: the **language** in effect and,
  in DSPF files, whether a **net section** is in effect. A chunk is parsed
  with the file's starting context, except that every chunk of a DSPF file
  but the first is assumed to start inside a net section; it records whether it changes the
  context (a `simulator lang=` statement; a `*|NET`, an instance section
  comment, a device, `.subckt` or `.ends` in DSPF) and whether its result
  depends on the DSPF section state (an R, C or L element before its first
  marker). Once every chunk of the
  file is parsed, a sequential pass computes the real context at each chunk
  start and the chunks parsed with a wrong one are parsed again (read again
  with `pread`; for a gzip file, decompressed again). Extraction outputs
  rarely need it: nearly all of a large DSPF file is net sections. The
  assumption matters for memory: parasitic elements first read as designed
  ones would all be stored until their chunk is parsed again, so that memory
  would grow with the file (REQ-CMP-033). The scaling test checks that no
  chunk of its files is parsed twice.
- In Spectre, the context also tells whether an `if` or `else` at the end of
  the previous chunk waits for its body. The marks of `if`, `else` and
  function statements are joined by one sequential pass over the items of
  the files that hold some, before the merge (REQ-PAR-026, REQ-PAR-027).
- A chunk is split at its `simulator lang=` lines; each part is parsed by
  the parser of its language. The statement itself is consumed.
- Parasitic elements are reduced into the element runs of their chunk
  ([streaming reduction](../comparison/reduction.md#streaming-reduction)); a
  chunk keeps only its designed elements, in a buffer compacted after the
  parse.

## Line checkpoints

A full line index of a 100 GB file would need gigabytes.

- **REQ-PAR-053** Each file keeps a sparse index: one checkpoint
  `(byte offset, line number)` every 64 KiB. A location `file:line` is
  turned into a byte range by reading forward from the nearest checkpoint,
  which the source view does on demand.

## Compressed files

- A gzip stream cannot be split. A `.gz` file is decompressed by one worker
  into a sequence of chunks; phases 1–3 then run on those chunks in parallel.
  Throughput is limited by decompression; `IN-I-GZIP-SERIAL` tells the user,
  and the user guide recommends uncompressed files for the largest inputs.
