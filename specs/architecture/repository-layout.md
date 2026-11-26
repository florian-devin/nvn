# Repository layout

> Status: Draft
> Related: [overview](overview.md), [testing](../quality/testing.md)

```
nvn/
├── cmd/
│   └── nvn/                 main package: flag parsing, mode dispatch
├── internal/
│   ├── cli/                 sub-commands, browser launcher, exit codes
│   ├── resources/           CPU and memory allocation detection (LSF, cgroups)
│   ├── parallel/            worker pool, chunk scheduler, ordered merging
│   ├── source/              file access, input discovery, line indexes
│   ├── detect/              dialect detection
│   ├── lex/                 line joining, comments, tokens (per dialect)
│   ├── parse/
│   │   ├── spice/           SPICE family: generic, HSPICE, Eldo, CDL
│   │   ├── spectre/         Spectre native syntax
│   │   └── dspf/            DSPF structured comments on top of spice/
│   ├── include/             include and library resolution
│   ├── ir/                  intermediate representation types
│   ├── units/               number and suffix parsing
│   ├── expr/                parameter expression parser and evaluator
│   ├── elab/                elaboration: params, top cell, black boxes
│   ├── classify/            device kinds, pin roles, model types
│   ├── compare/
│   │   ├── normalize/
│   │   ├── hierarchy/
│   │   ├── reduce/
│   │   ├── match/
│   │   └── diff/
│   ├── query/               filter query language: lexer, parser, evaluator
│   ├── result/              result store, indexes, paging, facets
│   ├── config/              config files, presets, waivers
│   ├── export/              HTML, CSV, JSON writers
│   └── server/              HTTP API, auth, SSE, static assets
├── web/                     front-end (TypeScript)
│   ├── src/
│   │   ├── app/             routing, session state
│   │   ├── api/             typed API client (generated types)
│   │   ├── components/      reusable UI components (see ui/components.md)
│   │   ├── screens/         one folder per screen/tab
│   │   ├── query/           query box, syntax highlighting, completion
│   │   └── styles/          tokens.css and global styles
│   ├── public/fonts/        vendored WOFF2 fonts + licences
│   └── dist/                build output (git-ignored), embedded by Go
├── docs/
│   └── user-guide/          end-user documentation, embedded, served at /docs
├── testdata/
│   ├── parse/<dialect>/<case>/      input files + expected IR (JSON)
│   ├── compare/<case>/              a/, b/, options.toml, expected result
│   └── query/                       query parsing and evaluation cases
├── tools/
│   └── gennetlist/          synthetic netlist generator for benchmarks
├── scripts/                 build, release and offline-check scripts
├── specs/                   this specification
├── Makefile
├── go.mod / go.sum
├── vendor/                  vendored Go modules (offline backend builds)
└── .github/workflows/       CI
```

## Rules

- Go packages under `internal/` are not importable from outside the module.
- A package depends only on packages at the same level or below in the
  pipeline order (`source` → `detect` → `lex` → `parse` → `elab` → `compare`
  → `result` → `server`/`export`). `ir`, `units`, `expr` are shared leaves.
- The front end talks to the engine only through the HTTP API. API types are
  defined once in Go and TypeScript types are generated from them
  (see [HTTP API](../api/http-api.md)).
- Test fixtures live in `testdata/` next to the repository root so that both Go
  and end-to-end tests can use them.
