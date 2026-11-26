# Testing strategy

> Status: Draft
> Related: [repository layout](../architecture/repository-layout.md), [performance](../architecture/performance.md),
> [requirements](../product/requirements.md)

## Test levels

| Level | Tool | What |
| --- | --- | --- |
| Unit | Go `testing` | Lexers, value parsing, expression evaluation, classification, each reduction, refinement steps, query parser. |
| Parser golden | Go, `testdata/parse/<dialect>/<case>/` | Input files → expected IR JSON (`expected.json`) and diagnostics. |
| Compare golden | Go, `testdata/compare/<case>/` | `a/`, `b/`, `options.toml` → expected result JSON. |
| Metamorphic | Go | Properties that must hold for generated circuits (below). |
| Fuzz | Go native fuzzing | Lexers, parsers, expression and query parsers must never panic or hang. |
| Benchmarks | Go, `tools/gennetlist` | [Performance targets](../architecture/performance.md). |
| Front-end unit | Vitest | Component states, query highlighting, URL state, formatting. |
| End-to-end | Playwright + Firefox | Real binary with `--no-browser`; full user flows. |
| CLI | Go | Exit codes, terminal output, batch exports (golden). |

Golden files are regenerated with `go test ./... -update` and reviewed in the
pull request like code.

## Fixtures

- Small, hand-written, one feature per case, with a `README.md` line saying
  what the case checks and which `REQ-` it covers.
- **Rosetta set** — the same small circuits (inverter chain, sense amplifier,
  6T bit cell array, RC ladder) written by hand in every dialect (`spice`,
  `hspice`, `eldo`, `cdl`, `spectre`) plus an extracted DSPF/Spectre variant
  with sub-nodes and coupling caps. Every pair of schematic dialects must
  compare as identical; schematic vs extracted must give the documented,
  expected differences.
- Proprietary netlists never enter the repository. `testdata/private/` is
  git-ignored for local regression runs.

## Metamorphic properties

| Property | Requirement |
| --- | --- |
| Random renaming of instances and internal nets + statement shuffling → zero differences | REQ-CMP-041 |
| Adding one device → exactly one `b-only` | REQ-CMP-042 |
| Rewriting values with other suffixes (`0.42u` ↔ `420n`) → zero differences | REQ-PAR-020 |
| Splitting a MOS into parallel fingers with merge on → zero differences | REQ-CMP-032 |
| Same inputs, different core counts → identical JSON | REQ-CMP-001 |
| Spectre `M` vs SPICE `M` suffix | REQ-PAR-020 |

## End-to-end scenarios

1. `nvn --no-browser a.cir b.scs` → open URL → load screen shows both sides →
   compare → devices tab shows expected counts.
2. Folder input with includes and one missing include → include tree shows it
   → add search path → re-parse → resolved.
3. Filter with facets and the query box stay in sync; URL fragment restores the
   view.
4. Tolerance slider and parameter chips reclassify without a new run.
5. *Mark as expected* writes a waiver; re-run keeps it applied; changing the
   netlist value makes it stale.
6. Export HTML/CSV/JSON; the HTML report opens offline.
7. **Offline**: the whole suite runs in a network namespace with no external
   route; any non-loopback request fails the test (REQ-GEN-008).
8. Visual check: the three designed screens rendered at 1440 px are compared
   with reference screenshots (tolerance for anti-aliasing).

## Requirement traceability

- Tests mention the requirement IDs they cover (`// Covers: REQ-INC-004`).
- `go run ./tools/reqcheck` lists requirement IDs defined in `specs/` and the
  tests that cover them; CI fails on IDs referenced by tests but missing from
  the specs, and reports uncovered requirements.

## Continuous integration

Runs on every pull request:

1. Lint: `gofmt`, `go vet`, `golangci-lint`; `eslint`, `prettier`;
   `markdownlint` and an internal link check on `specs/`.
2. Unit, golden, metamorphic and CLI tests (Go, race detector on).
3. Front-end unit tests and build.
4. Offline bundle check (REQ-GEN-007).
5. End-to-end tests with Firefox ESR.
6. Benchmarks S and M against `main`.

Nightly: fuzzing (10 minutes per target), class L benchmark.

Coverage target: ≥ 80 % of lines in `parse`, `compare` and `query` packages.
