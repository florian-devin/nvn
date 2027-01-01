# nvn

**nvn** is a topology-aware SPICE netlist comparison tool for Linux.

It compares two netlists — for example a schematic netlist and its post-layout
(PEX) extraction — and reports which devices match, which parameters differ,
which devices exist on one side only, and how the capacitance between each pair
of nets has changed. Devices are matched by **connectivity and parameters**,
starting from the names both sides share.

```bash
nvn schematic.cir layout_pex.scs
```

The command starts a local server and opens the user interface in **Firefox**
(from 1.4, in a window of its own when its runtime is installed).
Everything runs on the local machine: nvn never needs or uses internet access.

## Status

The latest release is **v1.7.0**. Milestones M1 to M8 of the
[roadmap](specs/roadmap.md) and releases 1.1 to 1.7 are delivered.
The full specification lives in [`specs/`](specs/README.md).

### Implemented features

Available in the latest release (v1.7.0):

- **Inputs**: one or more files, or a folder, per side; gzipped files;
  entry files of a folder discovered automatically.
- **Dialects**: generic SPICE (ngspice-style), HSPICE, Eldo, CDL
  (`.spi`, `.cdl`), Spectre, DSPF and SPEF, detected per file.
- **Conditions and functions**: `.if` and Spectre `if` blocks, chosen per
  instance when they depend on its parameters, and user functions.
- **Includes and libraries**: `.include`, `.lib` and Spectre `include`
  statements resolved, with include paths and an include tree
  (`nvn parse --tree`).
- **Very large extractions**: files are parsed in parallel chunks and
  parasitic resistors and capacitors are folded and summed per net pair
  while parsing, so that memory stays flat as parasitics grow.
- **Comparison engine**: elaboration and flattening, name and parameter
  normalisation, reductions (parallel MOS, parallel and series R,
  capacitors per net pair, parasitic sub-node folding, optional series
  MOS stack merging), graph-based topology matching with net-name
  anchoring, parameter differences with tolerances, capacitance per net
  pair (also for values with an undefined parameter, by common factor),
  total parasitic resistance per net, manual device pairs, and groups of
  interchangeable devices whose pairs are arbitrary.
- **Hierarchy**: flatten mode, per-subcircuit mode, and cell-by-cell
  comparison of sides that have no top cell, including subcircuits
  defined inside other ones.
- **Simulator options and global parameters (1.6)**: listed for one
  netlist (`nvn parse --settings`) and compared between two, in SPICE
  dialects and Spectre; a difference makes `nvn compare` exit with 1
  ([spec](specs/comparison/options-and-parameters.md),
  [release note](docs/release/notes/v1.6.0.md)).
- **Finding what drives a net (1.7)**: `nvn trace` walks back from a net
  through gates, custom ones included, and pass gates
  ([spec](specs/cli/trace.md),
  [release note](docs/release/notes/v1.7.0.md)).
- **Model library comparison**: two SPICE model libraries compared
  section by section, model by model and bin by bin
  (`nvn compare --libraries`).
- **User interface** (in nvn's own window, or in Firefox): Load &
  configure screen with a control for every comparison option; Devices,
  Capacitance, Net mapping, Subcircuits, Options and Side-by-side source
  tabs; Models and Sections tabs in library mode; detail panel,
  reclassification, cross-links and URL state.
- **Filter query language** over device names, types, models, nets,
  parameters and differences, with facets and saved filters, shared by
  the UI and the batch mode.
- **Configuration**: user config, presets, project options file
  (`nvn.toml`), Settings dialog, waivers (*Mark as expected*).
- **Exports and batch mode**: self-contained HTML report, CSV, JSON (with
  its [JSON Schema](docs/schema/nvn.result-1.json)), exit codes for CI.
- **Multi-core and memory aware**: uses every CPU core allocated to the
  job (LSF slots, cgroup quota, affinity) and never more, and checks the
  job's memory limit before loading.
- **Embedded window (1.4)**: nvn opens its UI in a window of its own,
  drawn by a Chromium engine shipped in the full release archive, on
  hosts with no browser installed; Firefox stays the fallback
  ([spec](specs/cli/embedded-window.md)).
- **AI agents (1.5)**: bounded JSON output (`--json-detail`), queries on
  a saved result (`nvn query`), machine-readable errors and help, job
  sizing (`nvn estimate`), an agent skill (`nvn help agents`) and an MCP
  server (`nvn mcp`) ([roadmap](specs/roadmap.md#15--ai-agents-v150)).
- **Offline**: the UI, fonts and icons are embedded in the binary; nvn
  never uses the network. Embedded user guide (`/docs`), man page, and
  bash, zsh and tcsh completions.

```bash
nvn parse top.sp -I cells/ --set netlist.scale=1e-6
nvn parse --tree top.sp
nvn parse --json - top.sp > top.json
nvn parse -r extraction/          # a folder: its entry files are discovered
nvn compare schematic.cdl layout.dspf --json result.json --report report.html
nvn compare a.sp b.scs --preset "Schematic vs schematic" --set tolerance=1%
go run ./tools/gennetlist -format dspf -cells 1000 -size 100MB -o chain.dspf
```

### Known limitations

- Parallel efficiency is about 30 % with 4 workers: the parasitic fold
  and the matching refinement still run sequentially, so REQ-GEN-027 is
  not met.
- Classes L and XL have not been run on a reference host yet
  (REQ-GEN-021): support for netlists up to 100 GB is extrapolated from
  scaling tests up to 2 GB.

### Planned features

Candidates, not scheduled yet (see the [roadmap](specs/roadmap.md#after-10-candidates)):

- Point-to-point resistance between the pins of a net.
- Back-annotation of SPEF parasitics onto a schematic netlist of the same
  cell.
- Net waiver targets, device type rules and workers in the Settings
  dialog, settings applied without restarting nvn.
- Light theme.
- Netlist anonymiser (`nvn anonymize`) to share bug reports without
  proprietary names.
- Parallel parasitic fold and parallel refinement rounds, to remove the
  parallel efficiency limitation above.
- Lower memory per device.

## Building

```bash
make build        # needs Go ≥ 1.24 and Node.js 22; produces bin/nvn
make check        # lint, unit tests, offline bundle check, traceability
make e2e          # end-to-end tests in a loopback-only network namespace
make release      # archives in dist/
```

## Documentation map

| Topic | Where |
| --- | --- |
| User guide | [`docs/user-guide/`](docs/user-guide/index.md) |
| Product vision and requirements | [`specs/product/`](specs/product/) |
| Architecture and packaging | [`specs/architecture/`](specs/architecture/) |
| `nvn` command line | [`specs/cli/`](specs/cli/) |
| Inputs, formats, includes | [`specs/input/`](specs/input/) |
| Parsing and dialects | [`specs/parsing/`](specs/parsing/) |
| Comparison engine | [`specs/comparison/`](specs/comparison/) |
| Filtering and query language | [`specs/filtering/`](specs/filtering/) |
| User interface | [`specs/ui/`](specs/ui/) |
| Architecture decisions | [`specs/adr/`](specs/adr/) |
| Roadmap | [`specs/roadmap.md`](specs/roadmap.md) |

## Contributing

See [`CONTRIBUTING.md`](CONTRIBUTING.md). The repository is written in English.

## License

nvn is released under the [MIT License](LICENSE). Bundled third-party
components keep their own licences (`THIRD_PARTY_NOTICES.md` in the release
archive).
