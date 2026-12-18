# Performance targets

> Status: Draft
> Related: [overview](overview.md), [parallelism and resources](parallelism-and-resources.md),
> [chunked parsing](../parsing/chunked-parsing.md), [testing](../quality/testing.md)

Post-layout netlists are large: a block of a few thousand transistors produces
hundreds of thousands to millions of parasitic elements, and full-chip or
large-macro extractions reach **100 GB of text in a single file**.
Performance is a functional requirement: nvn MUST be usable on 100 GB inputs.

## Reference conditions

- Typical LSF jobs (decision OQ-12):
  - **small netlists**: 1 core, a few GB of memory;
  - **large netlists**: up to **64 cores on a single host with 500 GB** of
    memory.
- Reference host for classes L and XL: the large job above, with storage
  (local SSD or NFS) delivering at least 1 GB/s for parallel reads.
- **REQ-GEN-039** With 1 worker, nvn MUST run the pipeline without
  parallel overhead (work runs in-line, no chunk fan-out beyond what reading
  needs) so that small netlists in 1-core jobs are as fast as a sequential
  program.
- Size classes (per side):

  | Class | Netlist text | Parasitic elements | Designed devices | Tested in CI |
  | --- | --- | --- | --- | --- |
  | S | < 10 MB | < 100 k | < 10 k | every PR |
  | M | < 500 MB | < 10 M | < 1 M | every PR |
  | L | < 2 GB | < 40 M | < 2 M | nightly |
  | XL | **up to 100 GB** | up to 2 billion | up to 20 M | **never** — supported by design and scaling tests |

- **REQ-GEN-026** Class XL MUST be supported but MUST NOT be part of any test
  suite. Its support is demonstrated by the scaling tests in
  [testing](../quality/testing.md#scaling-tests) and by the memory model below.

## Throughput and time

| ID | Target |
| --- | --- |
| **REQ-GEN-020** | Lexing + parsing throughput ≥ 50 MB/s per worker, for one large file as well as for many files ([chunked parsing](../parsing/chunked-parsing.md)). |
| **REQ-GEN-021** | End-to-end compare (load A and B, compare, first results available) on the reference host: ≤ 2 s for class S, ≤ 60 s for class M, ≤ 5 min for class L, ≤ 30 min for class XL (I/O permitting). |
| **REQ-GEN-027** | Parallel efficiency, inputs in the page cache: ≥ 70 % up to 16 workers and ≥ 50 % at 64 workers (time with *n* workers ≤ `T₁ / (0.7 n)` resp. `T₁ / (0.5 n)`). |
| **REQ-GEN-028** | Time grows linearly with input size within a class and across classes (no super-linear stage). |
| **REQ-GEN-023** | Filter, sort and page a result of 1 M rows server-side in ≤ 300 ms, facet counts included (parallel scan). |
| **REQ-GEN-024** | The UI never renders more than one page of table rows (≤ 250) and, in the source view, more than the visible lines plus a small overscan; it stays responsive with 1 M-row results and 100 GB files. |
| **REQ-GEN-025** | Long jobs report progress at least every 500 ms (bytes read, chunks parsed, estimated time left) and can be cancelled within 1 s. |

## Memory model

Storing every parasitic element is impossible at 100 GB (billions of
elements). Memory is driven by what the comparison actually needs.

| Kept in memory | Cost |
| --- | --- |
| Designed devices (all parameters, origins, locations), counted over the whole comparison: netlist, elaborated design and result rows | ≤ 2,700 bytes each |
| Nets (names, aliases, flags), same scope | ≤ 400 bytes each |
| Capacitance aggregates per net pair (sums, counts, top contributors) | ≤ 64 bytes per pair + 32 bytes per kept contributor |
| Parasitic nodes resolved by network folding, deferred capacitor endpoints | ≤ 64 bytes each |
| Read buffers | ≈ 2 × workers × 16 MiB |
| Fixed | 256 MB |

The device and net costs were 300 and 200 bytes until M8, counting only
the elaborated design; `TestScalingDesignGrowth` measured the peak of a
whole comparison (both netlists, both designs and the classified result
are alive together) at about 2.7 KB per designed device including its
nets, and the costs were set from that measurement. The device cost was
2,200 bytes until 1.5: the peak then sat at ×1.22 of the model, at the
limit of REQ-GEN-022, and was raised to 2,700 bytes (peak ×1.0 of the
model from 22 to 192 MB of input, 2026-12-18).

- **REQ-GEN-022** Peak memory MUST stay within the model above (×1.2 for
  allocator and GC overhead). Parasitic elements resolved by DSPF net sections
  or by sub-node naming are **not stored**, so memory does not grow with their
  number ([streaming reduction](../comparison/reduction.md#streaming-reduction)).
  Source text is never kept in memory.
- The estimate used by the memory pre-check
  ([REQ-GEN-035](parallelism-and-resources.md#memory-limit)) applies this model
  to counts sampled from the first chunks of every file.
- Indicative XL budget: 20 M devices + 50 M nets + 200 M cap pairs with 4
  contributors kept → about 44 + 20 + 38 GB ≈ 102 GB per side, so two XL
  sides fit in the 500 GB reference job (the scaling test extrapolates
  about 110 GB for 2 × 20 M devices of its design family).

## Design rules that follow

- Byte-level lexer over positional reads; no regular expressions in the hot
  path; no file is loaded whole.
- Every stage parallel on the workers
  ([REQ-GEN-037](parallelism-and-resources.md#how-work-is-parallelised)).
- Net and model names are interned; nets and devices are referred to by
  32-bit integer IDs (64-bit where counts may exceed 2³² − 1).
- Parasitic resistors are folded and parasitic capacitors aggregated while
  parsing; the matcher works only on designed devices and folded nets.
- The result store keeps per-column indexes (status, kind, model) and
  precomputed numeric deltas, sharded for parallel scans.
- The UI requests pages and facet counts from the server; it never downloads a
  full result set.

## Benchmarks

`tools/gennetlist` generates synthetic netlists of classes S, M and L
(hierarchical schematic plus an extracted counterpart with sub-nodes and
coupling caps), streaming its output so that generation itself uses little
memory. CI runs S and M benchmarks on each pull request and fails on a
regression above 20 % against `main`; L runs nightly. No benchmark or test
generates or reads class XL inputs.
