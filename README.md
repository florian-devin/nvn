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

The project is in the **specification phase**. No code has been written yet.
The full specification lives in [`specs/`](specs/README.md).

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
