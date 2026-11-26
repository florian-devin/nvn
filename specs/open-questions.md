# Open questions

> Status: Draft

Points that need a decision or input from users. When a question is answered,
the relevant spec file is updated and the question is moved to *Resolved* with
a link to the pull request.

| ID | Question | Default until decided | Affects |
| --- | --- | --- | --- |
| OQ-01 | The design uses the working title "SpiceLens". Is the UI name **nvn**, SpiceLens, or another name? | UI shows "nvn" | [design tokens](ui/design-tokens.md), [components](ui/components.md) |
| OQ-02 | Confirm dialect details against the vendor manuals and real files used by the team: Eldo inline `!` comments, HSPICE `$` rules, `.lib` without section in Eldo, Spectre language of included files. | As specified, all configurable | [lexical rules](parsing/lexical-rules.md), [dialects](parsing/dialects/) |
| OQ-03 | Which extractors and output formats matter most (Calibre xRC/xACT, StarRC, Quantus; DSPF vs Spectre vs HSPICE output)? Anonymised samples are needed for fixtures. | All treated generically | [DSPF](parsing/dialects/dspf.md), [device classification](parsing/device-classification.md#parasitic-elements) |
| OQ-04 | Typical netlist sizes on the team's projects (the maximum is now known: 100 GB). | Classes S/M/L/XL as specified | [performance](architecture/performance.md) |
| OQ-05 | Should `vss` be a ground alias for topology matching by default (it already is for the capacitance view)? | No | [normalisation](comparison/normalization.md#nets) |
| OQ-06 | Should `nvn A B` start the comparison immediately (today: only with `--run`)? | Open the Load screen | [CLI](cli/nvn-command.md#interactive-mode) |
| OQ-07 | Oldest Linux distribution and Firefox version to support (RHEL 7 / Firefox ESR 115?). | Kernel ≥ 3.10, Firefox ESR ≥ 115 | [offline and packaging](architecture/offline-and-packaging.md#supported-platforms) |
| OQ-08 | Default location for the waiver file when none is given. | Directory of A's first entry file | [waivers](comparison/waivers.md#ui) |
| OQ-09 | Is manual device pairing needed in v1? | After 1.0 | [roadmap](roadmap.md) |
| OQ-10 | Project licence (proprietary/internal or open source)? | None chosen; no LICENSE file yet | [offline and packaging](architecture/offline-and-packaging.md#deliverables) |
| OQ-11 | Approve the proposed front-end stack (ADR-0004: React) or prefer an alternative (e.g. Svelte)? Go is accepted. | As proposed | [ADRs](adr/README.md) |
| OQ-12 | Typical LSF submission for nvn: cores and memory per job, single-host (`span[hosts=1]`) policy, X11 forwarding (`bsub -XF`) available? | 16 cores, 128 GB, single host | [parallelism](architecture/parallelism-and-resources.md#usage-with-lsf) |
| OQ-13 | Read throughput of the project storage (NFS) for large files, which bounds the XL time target. | ≥ 1 GB/s parallel reads | [performance](architecture/performance.md#reference-conditions) |
| OQ-14 | Are other schedulers (Slurm, Grid Engine, PBS) used anywhere? | Best-effort support | [parallelism](architecture/parallelism-and-resources.md#other-schedulers) |

## Resolved

| ID | Question | Decision |
| --- | --- | --- |
| OQ-11 (part) | Implementation language of the engine. | Go — [ADR-0002](adr/0002-go-single-binary.md) accepted by the product owner. |
