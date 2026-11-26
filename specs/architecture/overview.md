# Architecture overview

> Status: Draft
> Related: [repository layout](repository-layout.md), [offline and packaging](offline-and-packaging.md),
> [security](security.md), [performance](performance.md), [ADRs](../adr/README.md)

## Shape of the system

nvn is **one executable** (`nvn`) that contains:

1. the **engine** — loading, parsing, elaboration, reduction, matching, diff,
   filtering, exports — written in Go ([ADR-0002](../adr/0002-go-single-binary.md));
2. a **local HTTP server** bound to the loopback interface;
3. the **web UI** — a single-page application compiled to static files and
   embedded in the binary ([ADR-0003](../adr/0003-local-web-ui-in-firefox.md),
   [ADR-0004](../adr/0004-frontend-stack.md)).

```mermaid
flowchart LR
  user([User]) -->|nvn A B| cli[CLI]
  cli -->|start| srv[HTTP server<br/>127.0.0.1:port]
  cli -->|launch| ff[Firefox]
  ff -->|GET / static UI| srv
  ff -->|JSON API| srv
  srv --> eng[Engine]
  cli -->|batch mode| eng
  eng -->|read| fs[(Local files)]
  eng --> exp[Exporters<br/>HTML / CSV / JSON]
```

There is no other process, database or service. Firefox is the only external
program nvn starts.

## Modes

| Mode | Command | Server | Browser | Output |
| --- | --- | --- | --- | --- |
| Interactive | `nvn [A [B]]` | yes | Firefox opened | UI |
| Headless interactive | `nvn --no-browser [A [B]]` | yes | user opens the printed URL | UI |
| Batch | `nvn compare A B …` | no | no | report files + exit code |
| Inspect | `nvn parse FILE…` | no | no | statistics, diagnostics, optional JSON dump |

See [the command line spec](../cli/nvn-command.md).

## Engine pipeline

```mermaid
flowchart TD
  src[Input discovery<br/>files, folders] --> det[Format detection]
  det --> lex[Lexing<br/>per dialect]
  lex --> par[Parsing to IR<br/>+ include resolution]
  par --> elab[Elaboration<br/>params, top cell, black boxes]
  elab --> scope[Scope filters]
  scope --> norm[Normalisation]
  norm --> hier[Hierarchy<br/>flatten or per-subckt]
  hier --> red[Reduction<br/>folding, merges]
  red --> match[Matching]
  match --> diff[Diff<br/>params, caps, statuses]
  diff --> store[(Result store<br/>indexes, facets)]
  store --> api[API / exporters]
```

Each stage is a Go package with a narrow interface. Stages up to elaboration
run **per side**, in parallel for A and B. Every stage after parsing is a pure
function of its inputs and the comparison options, which makes golden testing
straightforward. Details:

| Stage | Spec |
| --- | --- |
| Input discovery | [input/sources.md](../input/sources.md) |
| Format detection | [input/format-detection.md](../input/format-detection.md) |
| Includes | [input/includes-and-libraries.md](../input/includes-and-libraries.md) |
| Lexing | [parsing/lexical-rules.md](../parsing/lexical-rules.md) |
| Parsing / IR | [parsing/intermediate-representation.md](../parsing/intermediate-representation.md) |
| Elaboration, values | [parsing/values-units-expressions.md](../parsing/values-units-expressions.md) |
| Comparison stages | [comparison/pipeline.md](../comparison/pipeline.md) |
| Filtering | [filtering/overview.md](../filtering/overview.md) |

## Session state

The server holds one **session** in memory:

- the loaded netlist of side A and side B (IR + diagnostics),
- the current comparison options,
- the most recent comparison result, identified by a run ID.

Loading a new netlist on one side invalidates the result. A re-run creates a
new run ID; the UI always queries a specific run ID so that stale responses
are ignored. Nothing is persisted between sessions except configuration,
presets and waivers ([config](../config/presets-and-config.md)) and files the
user explicitly exports.

## Concurrency and long operations

- nvn uses every CPU core allocated to it (LSF slots, cgroup quota, affinity)
  and adapts to the job's memory limit — see
  [parallelism and resources](parallelism-and-resources.md).
- Loading and comparing are **jobs** with a job ID, progress events
  (stage, processed bytes/items, total when known) and cancellation.
- All files, and fixed-size chunks of each large file, are lexed and parsed in
  parallel ([chunked parsing](../parsing/chunked-parsing.md)); results are
  merged in source order so that definitions keep their source order
  semantics.
- The UI receives progress through Server-Sent Events and can cancel a job.
- Engine functions take a `context.Context` and check it between work units.

## Error model

- **Diagnostics** (warnings and recoverable errors) are collected, never
  thrown: a netlist with an unknown statement still loads. Each diagnostic has
  a stable code, a severity, a message and a source location
  ([catalogue](../parsing/diagnostics.md)).
- **Fatal errors** (unreadable entry file, include cycle, no top cell) stop
  the job and are shown with the same location information.

## Source locations

Every IR object keeps the file ID, line and column of the statement that
created it, through includes and flattening. The UI uses them for the source
panel and the side-by-side source view; exports print `file:line`.
Source text is not kept in memory: the engine keeps per-file line offset
indexes and reads ranges back from disk on demand.
