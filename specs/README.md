# nvn specification

This folder is the source of truth for what nvn does and how it is built.
Code follows the spec; when they disagree, either the code has a bug or the
spec must be updated in the same pull request.

## How to read it

Start with the product documents, then go to the area you work on.

```
specs/
├── README.md                  ← you are here: index and conventions
├── roadmap.md                 milestones, one branch/PR per step
├── open-questions.md          undecided points, with owners
├── product/
│   ├── vision.md              goals, users, non-goals
│   ├── glossary.md            vocabulary used everywhere else
│   └── requirements.md        numbered requirements (REQ-…) and traceability
├── architecture/
│   ├── overview.md            components, process model, data flow
│   ├── repository-layout.md   where code lives
│   ├── offline-and-packaging.md  no-internet guarantee, single binary
│   ├── security.md            local server hardening
│   ├── parallelism-and-resources.md  multi-core, LSF slots, memory limit
│   └── performance.md         size classes (up to 100 GB) and targets
├── cli/
│   ├── nvn-command.md         command line, browser launch, batch mode
│   ├── embedded-window.md     nvn's own UI window (bundled CEF), Firefox fallback
│   └── trace.md               `nvn trace`: what drives a net
├── input/
│   ├── sources.md             files, folders, uploads, paste
│   ├── format-detection.md    dialect detection rules
│   └── includes-and-libraries.md  .include/.lib/include resolution
├── parsing/
│   ├── intermediate-representation.md  the in-memory netlist model
│   ├── lexical-rules.md       lines, continuations, comments, tokens
│   ├── chunked-parsing.md     parallel parsing of very large files
│   ├── values-units-expressions.md     numbers, suffixes, parameters
│   ├── device-classification.md        device kinds, pins, model types
│   ├── diagnostics.md         warning/error catalogue
│   └── dialects/              one file per dialect
│       ├── spice-generic.md
│       ├── hspice.md
│       ├── eldo.md
│       ├── cdl.md
│       ├── spectre.md
│       ├── dspf.md
│       └── spef.md
├── comparison/
│   ├── pipeline.md            stages and their order
│   ├── normalization.md       names, units, aliases, globals
│   ├── hierarchy.md           flattening and per-subcircuit mode
│   ├── reduction.md           merges and parasitic folding
│   ├── matching.md            topology matching algorithm
│   ├── parameter-diff.md      tolerance and statuses
│   ├── capacitance.md         net-pair capacitance analysis
│   ├── resistance.md          per-net parasitic resistance analysis
│   ├── options-and-parameters.md  simulator options and global parameters
│   ├── waivers.md             "mark as expected"
│   └── model-libraries.md     comparing two SPICE model libraries
├── filtering/
│   ├── overview.md            where filters apply, facets, saved filters
│   └── query-language.md      grammar, fields, operators
├── ui/
│   ├── design-tokens.md       colours, type, spacing (from the design)
│   ├── components.md          reusable UI components
│   ├── interaction-and-accessibility.md
│   └── screens/               one file per screen or tab
├── api/
│   └── http-api.md            local HTTP API between UI and engine
├── config/
│   └── presets-and-config.md  config files, presets, defaults
├── reports/
│   └── exports.md             HTML, CSV, JSON outputs
├── quality/
│   ├── testing.md             test strategy and fixtures
│   ├── synthetic-tests.md     random circuits, injected changes, known defects
│   └── test-corpus.md         open-source netlists used as test inputs
└── adr/                       architecture decision records
```

## Conventions

### Normative words

The key words **MUST**, **MUST NOT**, **SHOULD**, **SHOULD NOT** and **MAY**
are used as described in RFC 2119.

### File header

Every spec file starts with a status line:

```
> Status: Draft | Accepted | Implemented | Deprecated
> Related: <links to other spec files>
```

- **Draft** — under discussion, may change freely.
- **Accepted** — agreed; implementation may start; changes need a PR.
- **Implemented** — code exists and is covered by tests.
- **Deprecated** — kept for history; points to its replacement.

### Requirement IDs

Testable requirements carry an ID of the form `REQ-<AREA>-<NNN>`, for example
`REQ-INC-004`. IDs are never reused or renumbered. The master list with status
and traceability is in [`product/requirements.md`](product/requirements.md).
Tests reference the IDs they cover in their name or a comment.

| Area code | Spec folder |
| --- | --- |
| `GEN` | product, architecture |
| `CLI` | cli |
| `IN` | input/sources, input/format-detection |
| `INC` | input/includes-and-libraries |
| `PAR` | parsing |
| `DIA` | parsing/dialects |
| `CMP` | comparison |
| `FLT` | filtering |
| `UI` | ui |
| `API` | api |
| `CFG` | config |
| `EXP` | reports |

### Examples

Netlist examples are fenced with the dialect name (` ```spice `,
` ```spectre `, ` ```dspf `) and are kept small enough to be copied into a
test fixture. When an example is turned into a fixture, the spec links to it.

### Changing the spec

- Change the smallest relevant file; do not duplicate rules across files —
  link instead.
- If a rule moves, leave a one-line pointer at the old location.
- Record trade-offs and rejected alternatives in an ADR, not in the spec body.
