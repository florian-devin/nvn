# Performance targets

> Status: Draft
> Related: [overview](overview.md), [testing](../quality/testing.md)

Post-layout netlists are large: a block of a few thousand transistors produces
hundreds of thousands to millions of parasitic elements, and DSPF files of
several gigabytes exist. Performance is a functional requirement.

## Reference conditions

- Workstation: 8 cores, 32 GB RAM, local SSD or NFS.
- Size classes (elements = devices + parasitic elements, per side):

  | Class | Elements | Typical text size |
  | --- | --- | --- |
  | S | < 10 k | < 1 MB |
  | M | < 1 M | < 150 MB |
  | L | < 10 M | < 2 GB |

## Targets

| ID | Target |
| --- | --- |
| **REQ-GEN-020** | Lexing + parsing throughput ≥ 50 MB/s per core; files are parsed in parallel. |
| **REQ-GEN-021** | End-to-end compare (load A and B, compare, first results available): ≤ 2 s for class S, ≤ 60 s for class M, ≤ 10 min for class L. |
| **REQ-GEN-022** | Peak memory ≤ 300 bytes per parsed element plus 64 MB, excluding the page cache. Source text is not kept in memory. |
| **REQ-GEN-023** | Filter, sort and page a result of 1 M rows server-side in ≤ 300 ms, facet counts included. |
| **REQ-GEN-024** | The UI never renders more than one page of table rows (≤ 250) and, in the source view, more than the visible lines plus a small overscan; it stays responsive with 1 M-row results and multi-gigabyte files. |
| **REQ-GEN-025** | Long jobs report progress at least every 500 ms and can be cancelled within 1 s. |

## Design rules that follow

- Byte-level lexer over large buffered reads (or `mmap`), no regular
  expressions in the hot path.
- Net and model names are interned; nets and devices are referred to by
  32-bit integer IDs.
- Parasitic R/C elements are stored in compact struct-of-arrays form, separate
  from designed devices.
- Folding and merges run **before** matching so the matcher works on the
  reduced graph.
- The result store keeps per-column indexes (status, kind, model) and
  precomputed numeric deltas so that facet counts are incremental scans.
- The UI requests pages (`offset`, `limit`) and facet counts from the server;
  it never downloads a full result set.

## Benchmarks

`tools/gennetlist` generates synthetic netlists of each class (hierarchical
schematic plus an extracted counterpart with sub-nodes and coupling caps).
CI runs class S and M benchmarks on each pull request and fails on a
regression above 20 % against `main`; class L runs nightly.
