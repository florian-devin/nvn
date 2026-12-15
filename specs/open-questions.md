# Open questions

> Status: Draft

Points that need a decision or input from users. When a question is answered,
the relevant spec file is updated and the question is moved to *Resolved* with
a link to the pull request.

No open question at the moment. New questions are added here as
`| ID | Question | Default until decided | Affects |` rows.

## Resolved

Unanswered questions were resolved by accepting their proposed default
(product owner, 2026-11-26).

| ID | Question | Decision |
| --- | --- | --- |
| OQ-01 | Product name in the UI. | **nvn**, not "SpiceLens" — [design tokens](ui/design-tokens.md). |
| OQ-02 | Confirm dialect details against the vendor manuals and real files used by the team: Eldo inline `!` comments, HSPICE `$` rules, `.lib` without section in Eldo, Spectre language of included files. | As specified (Eldo `!`, HSPICE `$`, Eldo `.lib` without section, Spectre include language); all configurable. |
| OQ-03 | Which extractors and output formats matter most (Calibre xRC/xACT, StarRC, Quantus; DSPF vs Spectre vs HSPICE output)? Anonymised samples are needed for fixtures. | All extractors treated generically; fixtures come from open-source projects ([test corpus](quality/test-corpus.md)). |
| OQ-04 | Typical netlist sizes on the team's projects (the maximum is now known: 100 GB). | Size classes S/M/L/XL as specified. |
| OQ-05 | Should `vss` be a ground alias for topology matching by default (it already is for the capacitance view)? | `vss` is not a ground alias for topology matching; it is one for the capacitance view. |
| OQ-06 | Should `nvn A B` start the comparison immediately (today: only with `--run`)? | `nvn A B` opens the Load screen; `--run` starts the comparison immediately. |
| OQ-07 | Oldest supported platform. | **RHEL 8** minimum — [offline and packaging](architecture/offline-and-packaging.md#supported-platforms). |
| OQ-08 | Default waiver file location. | `~/.local/nvn/` (one file per comparison under `waivers/`) — [waivers](comparison/waivers.md#ui). |
| OQ-09 | Is manual device pairing needed in v1? | Manual device pairing after 1.0. |
| OQ-10 | Project licence (proprietary/internal or open source)? | Open source under the **MIT licence** (product owner, 2026-12-12): `LICENSE` at the repository root, shipped in the release archive. |
| OQ-11 | Implementation language and front-end stack. | Go ([ADR-0002](adr/0002-go-single-binary.md)) and React/TypeScript ([ADR-0004](adr/0004-frontend-stack.md)), both accepted. |
| OQ-12 | Typical LSF jobs and display. | 1 core for small netlists; up to 64 cores and 500 GB on one host for large ones. Firefox is opened on the execution host with the job's display, no X11 forwarding — [parallelism](architecture/parallelism-and-resources.md#usage-with-lsf), [performance](architecture/performance.md#reference-conditions). |
| OQ-13 | Read throughput of the project storage (NFS) for large files, which bounds the XL time target. | Assume ≥ 1 GB/s parallel reads for the XL target. |
| OQ-14 | Are other schedulers (Slurm, Grid Engine, PBS) used anywhere? | Slurm, Grid Engine and PBS supported on a best-effort basis; LSF mandatory. |
| OQ-15 | Which parameters define bin ranges? | FinFET libraries must work, most libraries are planar (product owner, 2026-12-12): default candidates `lmin lmax wmin wmax nfinmin nfinmax nfmin nfmax`, each family using the bounds its bins write — [model libraries](comparison/model-libraries.md#bins). ([#20](https://github.com/florian-devin/nvn/pull/20)) |
| OQ-16 | In netlist mode, does a changed model card make the device pair a `mismatch`? | No, flag only (product owner, 2026-12-12): `model_cards = "flag"` by default; `mismatch` on request — [model libraries](comparison/model-libraries.md#model-cards-in-netlist-comparisons). ([#20](https://github.com/florian-devin/nvn/pull/20)) |
| OQ-17 | Are built-in model parameter defaults per model family needed? | No (product owner, 2026-12-12): no built-in defaults; a parameter written on one side only is a difference unless the user sets `model_param_defaults` — [model libraries](comparison/model-libraries.md#pairing-and-diffing-models). ([#20](https://github.com/florian-devin/nvn/pull/20)) |
| OQ-18 | Does "`.lib` comparison" mean SPICE model libraries or Liberty timing libraries? | SPICE model libraries; Liberty stays out of scope (product owner, 2026-12-12) — [model libraries](comparison/model-libraries.md). ([#20](https://github.com/florian-devin/nvn/pull/20)) |
| OQ-19 | When a netlist device has fingers (`nf > 1`), is its bin selected with the total width W or the width per finger W/NF? | Total width W (product owner, 2026-12-12) — [model cards in netlist comparisons](comparison/model-libraries.md#model-cards-in-netlist-comparisons) ([#20](https://github.com/florian-devin/nvn/pull/20)). |
| OQ-22 | Do the team's hosts allow unprivileged user namespaces, so that the embedded window runs sandboxed? | Yes (product owner, 2026-12-15: `user.max_user_namespaces` is non-zero): the window runs with Chromium's namespace sandbox; the unsandboxed mode of REQ-CLI-019 stays for other sites — [rendering and sandbox](cli/embedded-window.md#rendering-and-sandbox) ([#31](https://github.com/florian-devin/nvn/pull/31)). |
| OQ-23 | Which glibc do the team's hosts have? | 2.28 (product owner, 2026-12-15: `ldd --version`), exactly the RHEL 8 minimum: no binary of the window runtime may need a newer symbol version, which the runtime check enforces (REQ-CLI-013, REQ-CLI-014) — [host baseline](cli/embedded-window.md#contents-and-host-baseline) ([#31](https://github.com/florian-devin/nvn/pull/31)). |
| OQ-20 | Should the embedded window be the default when available, or only used when no browser is found? | Window first (product owner, 2026-12-15): `window = "auto"` tries the embedded window before Firefox — [embedded window](cli/embedded-window.md#choosing-how-the-ui-opens), REQ-CLI-010 ([#31](https://github.com/florian-devin/nvn/pull/31)). |
| OQ-21 | Is a download of about 100 MB per architecture acceptable for the default archive? | Yes (product owner, 2026-12-15): the full archive with the window runtime is the default download; `nvn-cli` stays for batch use — [archives](cli/embedded-window.md#archives) ([#31](https://github.com/florian-devin/nvn/pull/31)). |
