# Testing strategy

> Status: Draft
> Related: [repository layout](../architecture/repository-layout.md), [performance](../architecture/performance.md),
> [requirements](../product/requirements.md)

## Test levels

| Level | Tool | What |
| --- | --- | --- |
| Unit | Go `testing` | Lexers, value parsing, expression evaluation, classification, each reduction, refinement steps, query parser. |
| Parser golden | Go, `testdata/parse/<dialect>/<case>/` | Input files → expected IR JSON (`expected.json`) and diagnostics. |
| Library golden | Go, `testdata/library/<case>/` | Library inputs → expected sections JSON (`nvn parse --sections --json`). |
| Compare golden | Go, `testdata/compare/<case>/` | `a/`, `b/`, `options.toml` → expected result JSON. |
| Query golden | Go, `testdata/query/` | `parse.txt` (query → AST), `errors.txt` (query → error ranges and messages), `eval.txt` (query → matching rows of `rows.json`). |
| Metamorphic | Go | Properties that must hold for generated circuits (below). |
| Synthetic | Go, `internal/synth` | Random circuits in every dialect: rewritten without a change → zero differences, with one injected change → always reported ([synthetic tests](synthetic-tests.md)). |
| Fuzz | Go native fuzzing | Lexers, parsers, expression and query parsers must never panic or hang. |
| Resource detection | Go | CPU and memory allocation from fake LSF variables, host files, cgroup v1/v2 trees and affinity masks ([parallelism](../architecture/parallelism-and-resources.md)). |
| Benchmarks | Go, `tools/gennetlist` | [Performance targets](../architecture/performance.md). |
| Scaling | Go, `tools/gennetlist` | Linear time, flat parasitic memory and parallel efficiency (below). |
| Front-end unit | Vitest | Component states, query highlighting, URL state, formatting. |
| End-to-end | Playwright + Firefox | Real binary with `--no-browser`; full user flows. |
| CLI | Go | Exit codes, terminal output, batch exports (golden). |

Golden files are regenerated with `go test ./internal/parse -update` and
reviewed in the pull request like code.

A parser golden case is a folder `testdata/parse/<dialect>/<case>/` with
`README.md` (what it checks, which `REQ-` it covers), the entry file
`top.<ext>` and any included files, an optional `args.txt` (one option per
line: `-D name=value`, `-I dir`, `--set key=value`, `--dialect d`,
`--entry file`, `--env NAME=VALUE`), and `expected.json`, the output of
`nvn parse --json` with the case folder written as `.`. The dialect of the
folder name is forced on the entry files. Every case also runs with 64-byte
chunks on 4 workers and must give the same JSON (REQ-PAR-052, REQ-GEN-038).

A library golden case is a folder `testdata/library/<case>/` laid out like
a parser golden case (`README.md`, entry file `top.<ext>`, optional
`args.txt`), whose `expected.json` is the output of
`nvn parse --sections --json` with the case folder written as `.`: the
library detection, the files of the side, and per section the files it
reached, its counts, parameters, models, subcircuits and diagnostics.
Dialects are detected unless `args.txt` forces one. Every case also runs
with 64-byte chunks on 4 and 8 workers and must give the same JSON
(REQ-CMP-081). Regenerate with
`go test ./internal/parse -run TestLibraryGolden -update`.

Running the end-to-end suite locally: `make e2e` (Firefox from
`npx playwright install firefox`). Where only Chromium is available, set
`NVN_E2E_BROWSER=chromium` (add `NVN_E2E_EXECUTABLE=/usr/bin/google-chrome`
to use an installed Chrome). CI runs the suite in Firefox and in Chromium,
each time also with the window mode forced (`NVN_E2E_CLIENT=window`: the
launch URL carries `client=window`, so exports and presets go through
nvn's file browser, REQ-UI-023).

A compare golden case is a folder `testdata/compare/<case>/` with
`README.md`, the inputs `a/` and `b/` (folders, read with folder
discovery), an optional `args.txt` (one `nvn compare` option per line,
its value after the first space), `exit.txt` (the expected exit code) and
`expected.json`, the indented output of `nvn compare --json -` with the
case folder written as `.`. Every case also runs with 4 workers and must
give the same output. Options are given as arguments until option files
arrive with the TOML configuration (M7). Regenerate with
`go test ./internal/cli -run TestCompareGolden -update`.

Library comparisons ([model libraries](../comparison/model-libraries.md))
use compare golden cases too, under `testdata/compare/lib-<case>/`, with
`--libraries` in `args.txt` when the case checks the forced mode. Cases,
one rule each: a corner parameter change seen on the section parameter and
on the model parameters it moves; a structural change (`level`); a family
re-binned with the same coverage; a FinFET family binned in L and fin
count (`nfinmin`/`nfinmax`) with the default options; a coverage gap; bins re-numbered only; a
bin that leaves out a bound its family writes (default bound, still paired
by range); a `.if` on a section parameter taking different branches in two
sections; two encrypted files with the same base name in different
directories; two bins of one side with equal ranges; a library with
`.option scalm` and bounds written in µm; bins whose bounds pair only
after rounding (`1u` and `0.5u*2`) with identical coverage; a standalone
corner file paired with section `ff` through `section_map` `(file)`; a
section renamed and paired by `section_map`; a model renamed and paired by
`model_map`; a section on one side only; an expression changed with the
same value; a macro-model subcircuit changed; an encrypted block changed;
automatic mode detection for a library, a plain model file, a model
file with macro-model `.subckt` wrappers and a cell library. A **library Rosetta** case writes one small library (two
sections, a binned family, a macro-model) in `hspice`, `eldo` and
`spectre`: every pair compares with zero differences. The corpus file
`sky130.lib.spice` compared with itself gives zero differences with its
missing includes reported.

Implementation notes (1.2 step 3, step 4): the library compare cases are
in `testdata/compare/lib-*`, `lib-subckt`, `lib-encrypted` and `lib-ahdl`
for step 4. The library Rosetta case, macro-model included, is in
`testdata/rosetta/library/` and run by `TestRosettaLibraryCompare` in
`internal/cli`. Encrypted keys (base names in two folders, a moved
library, ordinals under `.if`) and cells per section are
`TestEncryptedKeys` and `TestCellsPerSection`. The library metamorphic
properties are `internal/compare/library/library_test.go`, and
`TestCorpusLibrarySelfCompare` compares `sky130.lib.spice` and
`cornerMOSlv.lib` with themselves. The library memory scaling test is not
written yet.

Query golden files are regenerated with `go test ./internal/query -update`.
The device store test `TestStoreMillionRows` builds 1 M synthetic rows and
checks the listing time (REQ-GEN-023) against `NVN_STORE_BUDGET_MS`
(default 1,500 ms, so that shared CI runners pass; the 300 ms target is
measured on the reference host); it is skipped with `-short` and the race
detector.

## Fixtures

- Small, hand-written, one feature per case, with a `README.md` line saying
  what the case checks and which `REQ-` it covers.
- **Rosetta set** — the same small circuits (inverter chain, sense amplifier,
  6T bit cell array, RC ladder) written by hand in every dialect (`spice`,
  `hspice`, `eldo`, `cdl`, `spectre`) plus an extracted DSPF/Spectre variant
  with sub-nodes and coupling caps. Every pair of schematic dialects must
  compare as identical; schematic vs extracted must give the documented,
  expected differences. The set is in `testdata/rosetta/<circuit>/`
  (`spice.cir`, `hspice.sp`, `eldo.cir`, `cdl.cdl`, `spectre.scs`,
  `extracted.dspf`, `extracted.scs`). `TestRosetta*` in `internal/parse`
  checks that the schematic files parse to the same IR (names without
  case, no locations) and that the extracted variants fold to their
  designed devices with the totals of its `README.md`;
  `TestRosettaCompare` in `internal/cli` compares every pair of schematic
  files (zero differences) and the extracted variants (the differences of
  the `README.md`).
- **Open-source corpus** — real netlists from open PDKs and tools, with
  licences and provenance, in `testdata/external/`
  ([test corpus](test-corpus.md)).
- Proprietary netlists never enter the repository. `testdata/private/` is
  git-ignored for local regression runs.

## Metamorphic properties

| Property | Requirement |
| --- | --- |
| Random renaming of instances and internal nets + statement shuffling → zero differences | REQ-CMP-041 |
| Adding one device → exactly one `b-only` | REQ-CMP-042 |
| Rewriting values with other suffixes (`0.42u` ↔ `420n`) → zero differences | REQ-PAR-020 |
| Splitting a MOS into parallel fingers with merge on → zero differences | REQ-CMP-032 |
| Same inputs with `-j 1`, `-j 2`, `-j 8` → byte-identical JSON | REQ-CMP-001, REQ-GEN-038 |
| Every parser golden test with 64-byte chunks → same IR as with normal chunks | REQ-PAR-052 |
| Capacitor statements shuffled → identical sums (exact fixed point) | REQ-CMP-062 |
| Spectre `M` vs SPICE `M` suffix | REQ-PAR-020 |
| Library: sections, models and parameters reordered, a model moved into an included file → zero differences | REQ-CMP-081, REQ-CMP-084 |
| Library: bins re-numbered (`nch.3` ↔ `nch.7`) → zero differences | REQ-CMP-085 |
| Library: one card parameter changed in a shared file → one changed parameter per section that reaches it, one grouped row | REQ-CMP-083, REQ-CMP-084 |
| Library: same inputs with `-j 1`, `-j 2`, `-j 8` → byte-identical JSON | REQ-CMP-089 |

Implementation notes (M4): the properties above run on random flat
circuits in `internal/compare` (`TestRenameShuffleInvariance`,
`TestOneExtraDevice`, `TestSuffixRewrite`, `TestFingerSplit`,
`TestWorkersDeterminism`, `TestCapShuffleExactSums`).
`BenchmarkCompare` compares the `tools/gennetlist` schematic with its
DSPF extraction (`NVN_BENCH_CELLS` inverters, 20 000 by default, 250 000
for class M) and reports the time per stage.

## Scaling tests

nvn must handle 100 GB inputs (class XL), but **no test uses inputs of that
size**: they would need hours and terabytes of CI storage. XL support is shown
by measuring how cost grows on smaller inputs and checking it against the
[memory model](../architecture/performance.md#memory-model).

- **REQ-GEN-029** No test, benchmark or fixture may generate or read a netlist
  larger than 2 GB. The largest inputs are class L, nightly only.
- `tools/gennetlist` generates one design family at several sizes by scaling
  the parasitic density only (same designed devices and nets), and at several
  sizes by scaling the design (more devices and nets). Output is streamed to
  disk; nothing is kept in memory.
- Assertions:

  | Check | Sizes | Requirement |
  | --- | --- | --- |
  | Time grows linearly with input size (linear fit R² ≥ 0.95, slope within the throughput target) | up to 64 MB per PR (temporarily; was 50 MB → 400 MB); up to 2 GB nightly | REQ-GEN-020, REQ-GEN-028 |
  | Memory does not grow when only parasitic density grows (retained ≤ 5 % between the smallest and largest input; peak within a budget independent of the input size) | same | REQ-GEN-022, REQ-CMP-033 |
  | Peak memory matches the memory model within ×1.2 when the design grows | same | REQ-GEN-022 |
  | Library: retained memory grows with distinct parameter values, not with sections (10 → 40 sections reaching the same shared model file: ≤ +10 %), from libraries generated by `tools/gennetlist -library` | up to 200 MB of library text | REQ-CMP-089 |
  | Parallel efficiency ≥ 70 % from 1 worker to the runner's core count (max 16), inputs in the page cache | class M | REQ-GEN-027 |
  | Memory pre-check estimate within ±25 % of the measured peak | classes M and L | REQ-GEN-035 |

- The nightly job publishes the measured curves and the extrapolated XL time
  and memory for the reference host, so regressions in scaling are visible
  before they matter.
- Implementation notes (M3): `TestScalingFlatParasiticMemory` parses the
  `tools/gennetlist` family (DSPF and HSPICE-style extraction, 300
  inverters) at four parasitic densities up to `NVN_SCALING_MAX_MB`
  (16 MB by default, 64 MB in the CI scaling job — temporarily, to keep
  pull-request CI cheap; it was 400 MB — at most 2047, below 2 GB), with
  1 MiB chunks on 2 workers. It measures the heap retained by the result,
  without the line checkpoints, which grow with the file size (must not
  grow by more than 5 %) and the peak live heap marked by the garbage
  collector, with a 10 % GC target (the smaller of two runs). The peak must
  stay within a budget that does not depend on the input size: the result,
  plus 32 times the chunk size per worker for the chunks in flight, plus
  16 MB. Peaks are not compared between sizes: the chunks in flight when
  the collector runs make them vary by ±20 % on CI runners. No chunk may
  be parsed twice, which costs memory that small inputs do not show
  (`TestDSPFChunksParsedOnce` checks it on a small file, also compressed).
  It is skipped with `-short` and
  with the race detector. The time and design-growth checks come with
  their stages (M4, M8).
- Implementation notes (M8): `TestScalingDesignGrowth` (in
  `internal/compare`) compares the `tools/gennetlist` schematic with its
  DSPF extraction (3 sub-nodes per net) at four design sizes doubling up
  to `NVN_SCALING_MAX_MB` of input, both files together; it runs only when
  that variable is set (64 in the pull-request scaling job, 200 nightly on
  hosted runners, whose 16 GB do not hold the 2 GB point; at most 2047, and
  every point is sized before it is written so that the two inputs stay
  below 2 GB, REQ-GEN-029). Each
  point is timed (best of two, page cache warm) with the peak live heap
  sampled every millisecond at a 10 % GC target. It asserts, with
  `NVN_SCALING_TIMING=1` only (nightly and the reference host, since
  timings on shared runners vary), a linear fit R² ≥ 0.95 and time per
  byte growing at most ×1.5 between the second and the largest point
  (REQ-GEN-028); always, peak heap ≤ 1.2 × the memory model
  (devices, nets, pairs) + 64 MB (REQ-GEN-022); from 100 MB, the pre-check
  estimate without its fixed part within ±25 % of the peak (REQ-GEN-035);
  and, when set, `NVN_SCALING_MIN_MBPS` (per worker, end to end) and
  `NVN_SCALING_MIN_EFFICIENCY` (T₁ / (n · Tₙ) on the largest point,
  REQ-GEN-027). It logs the XL extrapolation (time from the fit for
  100 GB of DSPF; memory from the peak per device for 2 × 20 M devices) and
  writes everything to `NVN_SCALING_REPORT` as JSON, which the nightly job
  publishes. Measured on a 4-core development host at 64 MB: R² 0.998,
  5.5 MB/s end to end with 4 workers, peak ×1.1–1.2 of the model, about
  30 % parallel efficiency, XL ≈ 5 h on that host and ≈ 110 GB.
- Nightly (`.github/workflows/nightly.yml`): every fuzz target for 10
  minutes with a cached corpus (crashers are uploaded), the flat-memory
  test up to 2 GB, the design-growth test up to 400 MB, and
  `BenchmarkCompare` with 500 k cells (1 M devices per side), and the
  [synthetic tests](synthetic-tests.md) on new circuits. "Fuzzing
  clean for a week" is read from that job's history.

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
9. Two model libraries → load screen switches to library mode and pre-fills
   the section mapping → compare → Models tab grouped by item → Sections
   matrix cell opens the detail panel → *Mark as expected* on a card
   parameter. (`web/e2e/library.spec.ts`, on `lib-corner-param`, since
   1.2 step 5.)

## Embedded window tests

For the planned [embedded window](../cli/embedded-window.md):

- **Go unit tests** (`internal/cli`, `internal/window`): the order of
  REQ-CLI-010 and the modes of REQ-CLI-011 as a table over flags,
  environment, config and fake availability results; usage errors; the
  runtime lookup and `MANIFEST` checks; the messages on file descriptor 3
  (each message, silence until the start-up timeout, early exit, exit
  code 10, Chromium noise on stdout ignored); the URL written on stdin and
  absent from the helper's argv and environment (REQ-CLI-015); the
  private environment of REQ-CLI-023 as a table over input environments
  (`XAUTHORITY` set, unset with and without `~/.Xauthority`); the stop
  sequence of REQ-CLI-021 against a fake helper that ignores stdin and
  `SIGTERM`. These tests need no CEF: the cgo package builds only with
  the `cef` tag.
- **Helper tests** (`cmd/nvn-window`, without CEF: the decisions live
  in files without the `cef` tag): navigation policy (REQ-CLI-016) on a
  table of URLs; the CEF switch list of REQ-CLI-017 and REQ-CLI-018
  (golden); sandbox detection with a failing namespace probe
  (REQ-CLI-019); test switches accepted only with the `window_test` tag
  (REQ-CLI-022, run with and without the tag).
- **Runtime check** (CI, amd64 and arm64 native runners,
  `scripts/runtime/check.sh` with `tools/winruntime check`): in a minimal
  Rocky Linux 8 container with no X11, GTK, NSS, fonts or browser (the
  script refuses a container that has them): the dynamic loader
  (`ld.so --list` with `LD_BIND_NOW` and `LD_WARN`, what `ldd -r` runs)
  resolves every library, symbol and symbol version of every ELF file of
  the runtime inside the runtime; every ELF
  file has the `RUNPATH` of REQ-CLI-013; the libraries opened at run time
  are present; no ELF file needs a glibc symbol version above 2.28; the
  `MANIFEST` matches; `chrome-sandbox` is absent; a copy without
  `libnss3.so` fails the check. Then, with Xvfb in a separate container
  (`scripts/runtime/helper-check.sh`), the release helper loads the page
  of `nvn --no-browser`, reports `ready`, opens no debugging port when
  given `--remote-debugging-port`, and exits with code 0 when its stdin
  closes; a `window_test` helper must open the port, so that the check is
  shown to see one, then, with `--close-after-load`, report `closed` and
  still exit with code 0 when its stdin closes during CEF's shutdown. One
  more run of the release helper, on a runner whose kernel allows
  unprivileged user namespaces and in a container without Docker's
  seccomp and AppArmor profiles, must report the namespace sandbox
  (REQ-CLI-013, REQ-CLI-014, REQ-CLI-019, REQ-CLI-020, REQ-CLI-022).
- **Window smoke tests** (`scripts/runtime/window-smoke.sh`, run by
  `scripts/runtime/build.sh` in the `Window runtime` workflow on amd64 and
  arm64, which the CI calls for every pull request): the real `nvn`, built for the runtime's version with the front
  end, and the release runtime in the layout of the full archive
  (`bin/nvn`, `libexec/nvn/`), in the bare Rocky Linux 8 container. The X
  server (Xvfb) runs in a **separate container** and shares only its
  socket directory (`/tmp/.X11-unix`) and shared memory, so that the
  window container gets no X11 or fontconfig library from the test
  set-up. `HOME` is a fresh empty directory. The scenarios run twice:
  with Docker's default seccomp and AppArmor profiles, where the
  renderer sandbox is `off`, and, on runners whose kernel allows
  unprivileged user namespaces, without them, where it must be
  `namespace` (the team's hosts, OQ-22); scenario 6 and the packet
  capture run only in the first. Sandboxed processes are not dumpable, so the reads of scenarios
  2 and 3 run as root with `CAP_SYS_PTRACE` (`docker exec --privileged`)
  and any read that fails fails the test. Scenarios:
  1. `nvn -v` (mode `auto`, on `testdata` inputs) prints `Opening the
     nvn window`, which needs the page to have loaded (REQ-CLI-010), and
     logs the expected sandbox; with `off`, it prints the note with the
     reason (REQ-CLI-019).
  2. While the window is open, `/proc/<pid>/maps` of the helper and of
     every CEF sub-process, at least one renderer among them, maps no
     shared library outside the runtime
     directory except glibc's own (`libc`, `libm`, `libdl`, `libpthread`,
     `librt`, `libresolv`, `libnss_*`, the dynamic loader) (REQ-CLI-013).
     With `namespace`, the renderer is in another user namespace than the
     helper; with `off`, in the same one.
  3. The token is in neither the command line nor the environment of the
     helper or any CEF sub-process (REQ-CLI-015).
  4. `SIGTERM` to `nvn`: `nvn`, the helper and every CEF process are gone
     within 4 s (REQ-CLI-021).
  5. After `nvn` exits, `HOME` holds nothing but nvn's own state file
     (`~/.local/state/nvn/`; no `.pki`, `.cache`, `.config`) and nvn's
     temporary directory is gone (REQ-CLI-017, REQ-CLI-023).
  6. `NVN_RUNTIME` pointing to an incomplete copy: `auto` prints the
     REQ-CLI-012 warning and starts a fake `firefox` from `PATH`;
     `--window` prints the reason and the URL and starts nothing.
  7. The window opens again; `xprop` in the X server's container reads
     its decoration: `WM_CLASS` `nvn`, `_GTK_THEME_VARIANT` `dark`, an
     nvn icon (32 or 128 px) and no maximum size in `WM_NORMAL_HINTS`
     (resizable, specs/cli/embedded-window.md#window-behaviour). Then
     Ctrl+Q is typed in it through the X server (`xdotool`): `nvn`
     prints `The nvn window was closed.`, exits with code 0, and no
     runtime process is left (REQ-CLI-020).

  In the first run the smoke container has a network (Docker's bridge),
  and `tcpdump` in a container that shares its network namespace
  captures every IP packet on every interface that is not to or from
  `127.0.0.1` or `::1` (ARP, ICMPv6 and MLD reports are left out: the
  kernel sends them when the container's interface comes up), from before nvn starts to the end: the capture
  must be empty (REQ-CLI-017, REQ-GEN-008). The capture only spans the
  scenarios, so a late timer would escape it: the guarantee is the
  resolver rule of REQ-CLI-017, which the capture confirms.
- **Go tests with a fake helper** (`internal/cli/window_test.go`, a shell
  script in a fake runtime): the window line and no browser; the URL on
  stdin only; the private environment; stdin closed on stop; `closed`
  stops nvn, unless another event stream is open; fallback to Firefox on
  `unavailable`, `failed`, an early exit (with the loader's message) and
  the start-up timeout; the modes and their usage errors; a helper that
  ignores `SIGTERM` is killed after about 3 s; a crash after `ready` is
  reported, with the end of `window.log`, and nvn keeps running; a
  non-zero exit after `closed` is not a crash; after `closed` alone, nvn
  waits about 5 s for the helper's exit; the note for the sandbox off;
  a process left by a helper that exits at start-up is killed.
- **End-to-end suite in the real window** (REQ-UI-021,
  `.github/workflows/e2e-window.yml`, `NVN_E2E_CLIENT=cef`): the whole
  suite runs with its pages in the embedded window, on amd64 for every
  pull request and on arm64 nightly. On a test's first `page.goto`, the
  fixture (`web/e2e/window.ts`) starts the `window_test` helper of the
  runtime built by the same run as nvn starts it (private environment,
  the launch URL with `client=window` on stdin, messages on fd 3) with
  `--remote-debugging-port`, waits for `ready` and connects Playwright to
  it (`connectOverCDP`); a navigation to another nvn opens a new window.
  The outside check listens to the requests of every window of the context (child windows included; the launch URL itself loads before Playwright connects). One test runs in
  this mode only: a same-origin `target="_blank"` link opens a new window
  with the session, and a navigation and a pop-up to another origin are
  refused and written to the helper's error file (REQ-CLI-016). The suite
  does not run in the offline namespace here, since the helper would be
  root in it; the packet capture of the smoke tests covers the window
  (REQ-GEN-008). The Firefox and Chromium runs of the suite stay as they
  are.
- **CEF freshness** (nightly): `cef.lock` against the CEF stable channel
  (REQ-CLI-014).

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
6. [Synthetic tests](synthetic-tests.md) with fixed seeds, without the race
   detector.
7. Benchmarks S and M against `main`; scaling tests up to 64 MB
   (temporarily lowered from 400 MB; the nightly job covers the larger sizes).

When `site/` changes, the website check (`make check-site`) runs too; `main`
is then deployed to GitHub Pages.

Nightly: fuzzing (10 minutes per target), class L benchmark, scaling tests up
to 2 GB, synthetic tests on about a million new comparisons.

Coverage target: ≥ 80 % of lines in `parse`, `compare` and `query` packages.
