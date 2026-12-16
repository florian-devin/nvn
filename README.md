# nvn

**nvn** is a topology-aware SPICE netlist comparison tool for Linux.

It compares two netlists — for example a schematic netlist and its post-layout
(PEX) extraction — and reports which devices match, which parameters differ,
which devices exist on one side only, and how the capacitance between each pair
of nets has changed. Devices are matched by **connectivity and parameters**,
not by instance name.

```bash
nvn schematic.cir layout_pex.scs
```

The command starts a local server and opens the user interface in **Firefox**.
Everything runs on the local machine: nvn never needs or uses internet access.

## Status

Milestones **M1 (skeleton)**, **M2 (SPICE family parsing)**, **M3
(Spectre, DSPF, folders, streaming reduction)** and **M4 (comparison
engine)** are implemented: `nvn`
detects the CPU and memory allocated to it (LSF, cgroups, affinity), starts
the authenticated local server, opens Firefox and serves the embedded UI
shell; `nvn parse` reads SPICE, HSPICE, Eldo, CDL, Spectre and DSPF
netlists and SPEF parasitics, gzipped or not (files or folders), with
their includes and libraries, detects the
dialect of every file, folds parasitic resistors and sums parasitic
capacitors per net pair while parsing, in parallel chunks, and prints what
it read (`--tree` for the include tree, `--json` for the parsed netlist).
`nvn compare` elaborates and flattens both sides, normalises names and
parameters, merges parallel devices, matches devices and nets by
topology, compares parameters and capacitance per net pair, prints a
summary and writes the result as JSON. The results screens come next
([roadmap](specs/roadmap.md)). The full
specification lives in [`specs/`](specs/README.md).

```bash
nvn parse top.sp -I cells/ --set netlist.scale=1e-6
nvn parse --tree top.sp
nvn parse --json - top.sp > top.json
nvn parse -r extraction/          # a folder: its entry files are discovered
nvn compare schematic.cdl layout.dspf --json result.json
nvn compare a.sp b.scs --preset "Schematic vs schematic" --set tolerance=1%
go run ./tools/gennetlist -format dspf -cells 1000 -size 100MB -o chain.dspf
```

## Building

```bash
make build        # needs Go ≥ 1.24 and Node.js 22; produces bin/nvn
make check        # lint, unit tests, offline bundle check, traceability
make e2e          # end-to-end tests in a loopback-only network namespace
make release      # archives in dist/
```

## Key capabilities (planned)

- Inputs: one or more files, or a folder, per side.
- Netlist dialects: HSPICE, Eldo, Spectre, CDL (`.spi`, `.cdl`), DSPF, and
  generic SPICE (ngspice-style).
- Full resolution of `.include` / `.lib` / Spectre `include` statements.
- Topology matching (graph-based), with net-name anchoring modes.
- Reductions: parallel MOS, parallel/series R, capacitors per net pair,
  parasitic sub-node folding.
- A filter query language over device names, types, models, nets, parameters
  and differences, shared by the UI and the batch mode.
- Multi-core: uses every CPU core allocated to the job (LSF slots, cgroup
  quota, affinity), and stays within the job's memory limit.
- Built for very large extractions: files up to 100 GB are parsed in parallel
  chunks and parasitic elements are reduced on the fly.
- Exports: self-contained HTML report, CSV, JSON. Batch mode for CI.

## Documentation map

| Topic | Where |
| --- | --- |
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
