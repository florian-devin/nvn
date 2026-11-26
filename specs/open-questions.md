# Open questions

> Status: Draft

Points that need a decision or input from users. When a question is answered,
the relevant spec file is updated and the question is moved to *Resolved* with
a link to the pull request.

| ID | Question | Default until decided | Affects |
| --- | --- | --- | --- |
| OQ-02 | Confirm dialect details against the vendor manuals and real files used by the team: Eldo inline `!` comments, HSPICE `$` rules, `.lib` without section in Eldo, Spectre language of included files. | As specified, all configurable | [lexical rules](parsing/lexical-rules.md), [dialects](parsing/dialects/) |
| OQ-03 | Which extractors and output formats matter most (Calibre xRC/xACT, StarRC, Quantus; DSPF vs Spectre vs HSPICE output)? Anonymised samples are needed for fixtures. | All treated generically | [DSPF](parsing/dialects/dspf.md), [device classification](parsing/device-classification.md#parasitic-elements) |
| OQ-04 | Typical netlist sizes on the team's projects (the maximum is now known: 100 GB). | Classes S/M/L/XL as specified | [performance](architecture/performance.md) |
| OQ-05 | Should `vss` be a ground alias for topology matching by default (it already is for the capacitance view)? | No | [normalisation](comparison/normalization.md#nets) |
| OQ-06 | Should `nvn A B` start the comparison immediately (today: only with `--run`)? | Open the Load screen | [CLI](cli/nvn-command.md#interactive-mode) |
| OQ-09 | Is manual device pairing needed in v1? | After 1.0 | [roadmap](roadmap.md) |
| OQ-10 | Project licence (proprietary/internal or open source)? | None chosen; no LICENSE file yet | [offline and packaging](architecture/offline-and-packaging.md#deliverables) |
| OQ-11 | Approve the proposed front-end stack (ADR-0004: React) or prefer an alternative (e.g. Svelte)? Go is accepted. | As proposed | [ADRs](adr/README.md) |
| OQ-13 | Read throughput of the project storage (NFS) for large files, which bounds the XL time target. | ≥ 1 GB/s parallel reads | [performance](architecture/performance.md#reference-conditions) |
| OQ-14 | Are other schedulers (Slurm, Grid Engine, PBS) used anywhere? | Best-effort support | [parallelism](architecture/parallelism-and-resources.md#other-schedulers) |

## Resolved

| ID | Question | Decision |
| --- | --- | --- |
| OQ-11 (part) | Implementation language of the engine. | Go — [ADR-0002](adr/0002-go-single-binary.md) accepted by the product owner. |
| OQ-01 | Product name in the UI. | **nvn**, not "SpiceLens" — [design tokens](ui/design-tokens.md). |
| OQ-07 | Oldest supported platform. | **RHEL 8** minimum — [offline and packaging](architecture/offline-and-packaging.md#supported-platforms). |
| OQ-08 | Default waiver file location. | `~/.local/nvn/` (one file per comparison under `waivers/`) — [waivers](comparison/waivers.md#ui). |
| OQ-12 | Typical LSF jobs and display. | 1 core for small netlists; up to 64 cores and 500 GB on one host for large ones. Firefox is opened on the execution host with the job's display, no X11 forwarding — [parallelism](architecture/parallelism-and-resources.md#usage-with-lsf), [performance](architecture/performance.md#reference-conditions). |
