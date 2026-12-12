# Open-source test corpus

> Status: Draft
> Related: [testing](testing.md), [format detection](../input/format-detection.md), [dialects](../parsing/dialects/)

Proprietary netlists cannot be used to build nvn. Real-world inputs come from
**open-source projects**, stored in `testdata/external/` with their licences
and provenance. Hand-written fixtures (one feature per case) and synthetic
netlists (`tools/gennetlist`) complete them.

## Policy

- **REQ-GEN-040** Every external file MUST have a `manifest.toml` entry
  (source repository, commit, original path, size, SHA-256, dialect, purpose)
  and its project's `LICENSE` next to it. CI verifies the checksums.
- **REQ-GEN-041** Only files under permissive licences (Apache-2.0, MIT,
  BSD) are committed. Copyleft files (GPL) are listed with
  `committed = false` and downloaded by `tools/fetchcorpus` on a connected
  machine (CI) into the git-ignored `testdata/external-fetched/`, checksum
  verified. Tests that need them are skipped when they are absent, so the
  suite still runs offline.
- External files are never edited. Derived fixtures (another dialect, an
  injected difference) are generated into `testdata/compare/` by a tool, and
  the derivation is recorded next to them.
- The fetch tool is a development tool. nvn itself never downloads anything
  ([offline](../architecture/offline-and-packaging.md)).
- Size limit: committed files ≤ 1 MB each, fetched files ≤ 50 MB each
  (and always ≤ 2 GB, REQ-GEN-029).

## Inventory

| Project | Licence | Files | Dialect | What it exercises |
| --- | --- | --- | --- | --- |
| [IHP Open PDK](https://github.com/IHP-GmbH/IHP-Open-PDK) (SG13G2) | Apache-2.0 | `sg13g2_stdcell.cdl`, `sg13g2_stdcell.spice` | CDL, SPICE | Same cell library in two dialects. |
| | | `SP01.spi` | SPICE | Lowercase `params:`, PDK MOS wrappers (`sg13_lv_nmos`), `.spi` extension. |
| | | `cornerMOSlv.lib` | SPICE | `.lib` sections with nested `.include` whose targets are absent. |
| | | `transistor_pnpMPA_spectre.scs` | Spectre | Real Spectre: `parameters` with `+` lines, `inline subckt`. |
| [SkyWater sky130 fd_pr](https://github.com/google/skywater-pdk-libs-sky130_fd_pr) | Apache-2.0 | `sky130.lib.spice` | SPICE | `.lib tt` / `.endl` corner sections. |
| [SkyWater sky130 fd_sc_hd](https://github.com/google/skywater-pdk-libs-sky130_fd_sc_hd) | Apache-2.0 | `sky130_fd_sc_hd__inv_1.spice` | SPICE | Schematic of a cell; `X` PDK devices; `w=650000u` relying on `scale`. |
| [OpenRAM](https://github.com/VLSIDA/OpenRAM) | BSD-3-Clause | `sram_2_16_1_sky130.sp`, `sram_2_16_1_freepdk45.sp` | SPICE | Deep hierarchy; the same SRAM in two technologies. |
| [Caravel analog user project](https://github.com/efabless/caravel_user_project_analog) | Apache-2.0 | `example_por.spice`, `example_por_tb.spice` | SPICE | Magic layout extraction and schematic test bench of the same circuit. |
| [netlist-parser](https://github.com/rohaansch/netlist-parser) | MIT | `sample.scs`, `sample.cir`, `sample.spi`, `sample_cdl.spi`, `sample_continuation.spi` | Spectre, SPICE, CDL | Small, readable cases per dialect. |
| [pyspectre](https://github.com/AugustUnderground/pyspectre) | MIT | `example.scs` | Spectre | Test bench: `include … section=`, `\` continuations, sources. |
| [KLayout-PEX](https://github.com/iic-jku/klayout-pex) | GPL-3.0 (fetched, not committed) | `sky130_fd_sc_hd__inv_1.pex.spice`, `r_wire_voltage_divider_li1.pex.spice`, `gcd.spice` | SPICE | Magic RC extraction (parasitic R and C, sub-nodes `A.n2`); empty black-box cells. |

The exact commits and checksums are in `testdata/external/manifest.toml`.

## How the corpus is used

| Test | Inputs | Expected |
| --- | --- | --- |
| Parse smoke test | Every corpus file | Loads with exactly the diagnostic codes and counts listed for it in `testdata/external/expectations.toml` (for example one `INC-E-NOT-FOUND` for section `mos_tt` of `cornerMOSlv.lib`), and gives the same IR with 64-byte chunks on 4 workers. An entry may read the file through `.lib path section` (`section`) and set `scale`. |
| Library sections | Corpus files with `sections` in `expectations.toml` (`cornerMOSlv.lib`, `sky130.lib.spice`) | Read in library mode, give exactly those sections in order, are detected as libraries, and give the same result with 64-byte chunks on 4 workers (REQ-CMP-080, REQ-CMP-081). |
| Checksums | Every committed file | SHA-256 and size equal the manifest; a `LICENSE` is next to it (REQ-GEN-040). |
| Dialect detection | Every corpus file | Detected dialect equals the manifest's `dialect`. |
| Cross-dialect identity | IHP `sg13g2_stdcell.cdl` vs `sg13g2_stdcell.spice`, per cell | Identical (per-subcircuit mode). |
| Schematic vs extraction | sky130 `inv_1` schematic vs KLayout-PEX `inv_1.pex.spice`, `scale = 1e-6` on both sides | Same topology; 2 MOS matched; capacitance pairs reported; parasitic R folded (sub-nodes `A.n*`). |
| Schematic vs layout | Caravel `example_por_tb.spice` vs `example_por.spice` | Matches after excluding test-bench sources; documented residual differences. |
| Technology migration | OpenRAM sky130 vs FreePDK45 SRAM, with `model_map` | Same topology; parameter mismatches everywhere (expected). |
| Spectre reading | `transistor_pnpMPA_spectre.scs`, `example.scs`, `sample.scs` | Parameters, inline subcircuits, sections and primitives in the IR golden files. |

## Gaps and how they are covered

No suitably licensed open-source **Eldo** netlist, **DSPF** file or Spectre
**extraction** output was found (searches on GitHub, PyPI and PDK repositories,
2026-11-26). They are covered by:

1. **Derived fixtures** — a converter in `tools/` rewrites corpus files into
   other dialects deterministically: SPICE → Eldo (`!` comments, `PARAM:`),
   SPICE → Spectre syntax, and the KLayout-PEX Magic extraction → DSPF (net
   sections built from its sub-nodes). Comparing a derived file with its
   source must report no difference.
2. **Hand-written fixtures** per dialect spec (`testdata/parse/<dialect>/`).
3. **Synthetic netlists** from `tools/gennetlist` for size and scaling.

New open-source sources are welcome: add them to the manifest with their
licence, following the policy above.
