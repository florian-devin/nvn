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
│   ├── parse/               loading of one side: chunk scheduling, ordered merge, deferred resolution
│   │   ├── item/            context-free chunk results (element runs, structural items)
│   │   ├── spice/           SPICE family: generic, HSPICE, Eldo, CDL
│   │   ├── spectre/         Spectre native syntax
│   │   └── dspf/            DSPF structured comments on top of spice/
│   ├── include/             include and library resolution
│   ├── ir/                  intermediate representation types
│   ├── units/               number and suffix parsing
│   ├── expr/                parameter expression parser and evaluator
│   ├── elab/                elaboration: top cell, per-instance params, flattening, pin roles
│   ├── classify/            device kinds, pin roles, model types
│   ├── compare/             pipeline, options and presets, capacitance, result document
│   │   ├── normalize/       names, ground aliases, shorts, parameters, models
│   │   ├── hierarchy/       per-subcircuit mode (M6)
│   │   ├── reduce/          shorted devices, merges
│   │   ├── match/           anchored partition refinement
│   │   └── diff/            parameter comparison and statuses
│   ├── gen/                 synthetic netlist family for benchmarks and scaling tests
│   ├── synth/               random netlists, oracle and known defects (tests only)
│   ├── query/               filter query language: lexer, parser, evaluator
│   ├── result/              result store, indexes, paging, facets
│   ├── config/              config files, presets, waivers
│   ├── export/              HTML, CSV, JSON writers
│   ├── policy/              tests of repository-wide rules (imports, vendoring)
│   ├── window/              embedded window: runtime MANIFEST, lookup, helper messages
│   └── server/              HTTP API, auth, SSE, static assets
│       └── api/             API types (source of web/src/api/types.gen.ts)
├── web/                     front-end (TypeScript)
│   ├── embed.go             Go package embedding dist/ into the binary
│   ├── e2e/                 Playwright end-to-end tests
│   ├── src/
│   │   ├── app/             routing, session state
│   │   ├── api/             typed API client (generated types)
│   │   ├── components/      reusable UI components (see ui/components.md)
│   │   ├── screens/         one folder per screen/tab
│   │   ├── query/           query box, syntax highlighting, completion
│   │   └── styles/          tokens.css and global styles
│   ├── public/fonts/        vendored WOFF2 fonts + licences
│   ├── src/strings.ts       every UI string (REQ-UI-001)
│   └── dist/                build output (git-ignored), embedded by Go
├── docs/
│   ├── release/             README shipped in the release archives
│   └── user-guide/          end-user documentation, embedded, served at /docs
├── site/                    public website (static page, GitHub Pages), not in the binary or archives
├── testdata/
│   ├── parse/<dialect>/<case>/      input files + expected IR (JSON)
│   ├── compare/<case>/              a/, b/, args.txt, exit.txt, expected.json
│   └── query/                       query parsing and evaluation cases
├── tools/
│   ├── gennetlist/          synthetic netlist generator for benchmarks
│   ├── gentypes/            Go API types → TypeScript (REQ-API-001)
│   ├── offlinecheck/        remote URL check of the built bundle (REQ-GEN-007)
│   ├── reqcheck/            requirement traceability
│   ├── sitecheck/           files, remote loads and versions of site/
│   └── winruntime/          window runtime MANIFEST writer and runtime check
├── scripts/                 release.sh, offline-run.sh (loopback-only namespace)
│   └── runtime/             window runtime: CEF lock and fetch, Rocky 8 build, bundle, check
├── third_party/cef/         cef.lock: the pinned CEF distribution (REQ-CLI-014)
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
- `site/` is separate from the product: nothing in `cmd/`, `internal/` or `web/`
  uses it. Like the UI, it loads nothing from another host.
- Test fixtures live in `testdata/` next to the repository root so that both Go
  and end-to-end tests can use them.
