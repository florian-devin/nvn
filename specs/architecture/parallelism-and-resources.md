# Parallelism and resources

> Status: Draft
> Related: [performance](performance.md), [chunked parsing](../parsing/chunked-parsing.md),
> [CLI](../cli/nvn-command.md), [ADR-0002](../adr/0002-go-single-binary.md)

nvn is multi-core. It runs on shared compute hosts, usually inside an **LSF**
job, and MUST use **all the CPU cores allocated to the job — and no more**.
Using the whole machine would steal cores from other users' jobs; using one
core would make 100 GB inputs unusable.

## CPU allocation

### Detection

- **REQ-GEN-030** At start-up nvn MUST compute the number of **workers** as:

  ```
  workers = override                                  if -j/--jobs, NVN_JOBS or config `jobs` > 0
          = max(1, min(affinity, cgroup_quota, scheduler_slots))   otherwise
  ```

  where each term is ignored when it is not available:

  | Term | Source |
  | --- | --- |
  | `affinity` | Number of CPUs in the process affinity mask (`sched_getaffinity`). Reflects `taskset`, cpusets and LSF CPU affinity (`-R "affinity[…]"`). |
  | `cgroup_quota` | cgroup v2 `cpu.max` (`quota period`, rounded up), or cgroup v1 `cpu.cfs_quota_us / cpu.cfs_period_us`. Reflects LSF and container CPU limits. |
  | `scheduler_slots` | Slots allocated **on this host** by the batch scheduler (below). |

- `-j 0` (the default) means automatic. The override is the only way to use
  more workers than detected.

### LSF

- **REQ-GEN-031** When `LSB_JOBID` is set, nvn MUST read the number of slots
  allocated on the current host, trying in order:
  1. `LSB_MCPU_HOSTS` (`"hostA 8 hostB 4"`): the count paired with this host
     (matched on short name or fully qualified name);
  2. `LSB_DJOB_HOSTFILE` (one line per slot): number of lines naming this
     host;
  3. `LSB_HOSTS` (one entry per slot): number of entries naming this host;
  4. `LSB_DJOB_NUMPROC`, then `LSB_MAX_NUM_PROCESSORS`, when the job runs on
     a single host.

  Host names are compared on their short form (`cmp042` matches
  `cmp042.example.com`), without DNS. When a list names a single host that
  does not match (LSF uses an alias), its slots are taken anyway: a
  single-host job runs on that host.
  If none gives a value, nvn uses 1 worker and raises `RES-W-NO-SLOTS`
  ("LSF job without slot information: using 1 core; pass -j to override").
- Plain `bsub` gives one slot; `bsub -n 16` gives 16.
- **REQ-GEN-032** nvn is a single process: when the allocation spans several
  hosts, it uses only the slots on the host where it runs and raises
  `RES-I-MULTI-HOST`, which recommends `-R "span[hosts=1]"`.

### Other schedulers

nvn MAY use the same rule with other schedulers when their variables are
present: Slurm (`SLURM_CPUS_PER_TASK`, else `SLURM_CPUS_ON_NODE`), Grid Engine
(`NSLOTS`), PBS/Torque (`NCPUS`, `PBS_NUM_PPN`). LSF support is mandatory;
the others are best effort.

### Override

- **REQ-GEN-033** An explicit worker count larger than the detected allocation
  is honoured but raises `RES-W-OVERSUBSCRIBED` ("-j 32 exceeds the 16 slots
  allocated by LSF job 812345").

## Memory limit

Very large inputs need a lot of memory, and an LSF job is killed when it
exceeds its memory limit. nvn adapts to the limit instead of being killed.

- **REQ-GEN-034** The memory limit is the smallest of: `--memory-limit` /
  `NVN_MEMORY_LIMIT` / config `memory_limit` (when set, it replaces
  detection); cgroup v2 `memory.max` or cgroup v1 `memory.limit_in_bytes`;
  `RLIMIT_AS`; `RLIMIT_RSS` (LSF applies `bsub -M` as a per-process RSS limit
  on many configurations); physical memory.
- nvn sets the Go runtime memory limit (`debug.SetMemoryLimit`) to 90 % of
  that value so that the garbage collector works harder before the limit is
  reached.
- **REQ-GEN-035** Before parsing, nvn estimates the peak memory of the job
  from file sizes and statistics sampled from the first chunks
  ([performance](performance.md#memory-model)). When the estimate exceeds 90 %
  of the limit, it raises `RES-W-MEMORY` with the estimate, the limit and its
  source — in the terminal, in the UI (side card banner) and in batch output.
  With `--strict` this is an input error.
- Implementation note (M3): the samples are the first 64 KiB of every entry
  file and folder file (included files are not known yet). Devices are
  SPICE device lines, and Spectre `name (nodes) master` lines; R, C and L
  count as devices except in extraction outputs; nets are taken as 1.5 per
  device and capacitance pairs as one per eight parasitic capacitors. It is
  a rough estimate for a warning; its accuracy is checked in M8.

## Reporting

- **REQ-GEN-036** The resources in use and where they come from MUST be
  visible:
  - in the terminal at start-up:

    ```
    nvn 1.0.0
      CPU     16 workers (LSF job 812345: 16 slots on cmp042)
      Memory  limit 120 GiB (cgroup memory.max)
    ```

  - in the UI (*Settings → About*, and the run meta tooltip "Compared in
    41 s on 16 workers");
  - in every export header and in `nvn parse` output.

## How work is parallelised

- `runtime.GOMAXPROCS` is set to `workers`. One shared work pool runs all
  CPU-bound tasks; I/O concurrency (outstanding positional reads) is
  `min(workers, 16)`.
- **REQ-GEN-037** Every stage whose cost grows with input size MUST run in
  parallel on the workers. Sequential work is limited to steps whose cost is
  proportional to the number of *structural events* (subcircuit boundaries,
  sections, includes) or to merging per-worker results. Inserting
  per-row keys into a hash map to number groups in first-occurrence
  order (ground merging, the Subcircuits nodes) counts as such a merge:
  the per-row work around it runs in parallel.

| Stage | Unit of parallel work |
| --- | --- |
| Reading and lexing | Fixed-size chunks of every file, all files at once ([chunked parsing](../parsing/chunked-parsing.md)) |
| Parsing | Chunks, with the context computed by a structure pass |
| Parasitic reduction | Streaming, inside the chunk workers ([reduction](../comparison/reduction.md#streaming-reduction)) |
| Elaboration / flattening | Instance subtrees |
| Normalisation, other reductions | Shards of devices and nets |
| Matching | Each refinement round: vertices in parallel, then a parallel sort to form classes |
| Diff, capacitance comparison | Shards of pairs |
| Result store, filtering, facets | Row shards scanned in parallel; sort orders by a parallel stable merge sort over fixed shards (`parallel.SortStable`) |
| Result views (Capacitance, Net mapping, Subcircuits) | Row and net shards; the Subcircuits tree is built level by level (totals bottom-up, pre-order positions top-down), with atomic counters; ground merging computes group keys and merged rows in parallel |
| Exports | Sections written from parallel producers, assembled in order |

- **REQ-GEN-038** Parallelism MUST NOT change results: work is split in units
  that do not depend on the number of workers (fixed chunk size, fixed
  shards), per-unit results are combined in unit order, and aggregated sums
  use exact fixed-point arithmetic ([capacitance](../comparison/capacitance.md#exact-sums)).
  Running with `-j 1` and `-j 64` gives byte-identical JSON (see
  REQ-CMP-001).
- The HTTP server and SSE stay responsive while all workers are busy: request
  handlers never wait for a compute task to finish.

## Usage with LSF

nvn opens Firefox **on the execution host**, the machine LSF sent the job
to, using the `DISPLAY` the job inherited from the submitting session (desktop
or VNC/remote-desktop session). No X11 forwarding (`bsub -XF`) is needed;
Firefox must simply be installed on the execution hosts. Firefox and nvn then
talk over `127.0.0.1` on that host.

```bash
# Small netlists: one core (plain bsub gives one slot)
bsub -Is nvn schematic.cdl layout.cdl

# Large netlists: 64 cores and 500 GB on a single host
bsub -Is -n 64 -R "span[hosts=1] rusage[mem=500G]" nvn schematic.cdl pex/

# Batch
bsub -n 64 -R "span[hosts=1] rusage[mem=500G]" -o nvn.log \
    nvn compare schematic.cdl pex/ --report out/report.html --json out/result.json
```

If the execution host cannot reach the display (no `DISPLAY` in the job),
nvn prints the URL and an SSH tunnel command instead
([REQ-CLI-004](../cli/nvn-command.md#browser-launch)).

These examples are also in the user guide and in `nvn help resources`.
