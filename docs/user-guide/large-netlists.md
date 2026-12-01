# Large netlists

nvn is built for extraction outputs of up to 100 GB in a single file.

## CPU cores

nvn uses every core allocated to the job, and no more: the smallest of the
CPU affinity, the cgroup CPU quota and the scheduler slots on this host
(LSF, and on a best-effort basis Slurm, Grid Engine and PBS). `-j N` or
`NVN_JOBS` sets the number of workers explicitly. The terminal shows what
was chosen and why:

```
  CPU     16 workers (LSF job 812345: 16 slots on cmp042)
  Memory  limit 120 GiB (cgroup memory.max)
```

nvn is a single process: when an LSF job spans several hosts, only the
slots on the execution host are used. Ask for one host:

```bash
# Small netlists: one core
bsub -Is nvn schematic.cdl layout.cdl

# Large netlists: 64 cores and 500 GB on one host
bsub -Is -n 64 -R "span[hosts=1] rusage[mem=500G]" nvn schematic.cdl pex/
```

## Memory

The memory limit is `--memory-limit` (`120G`) or `NVN_MEMORY_LIMIT`, else
the cgroup limit, the process limits and the physical memory. Before
reading, nvn estimates the memory a side needs from the size and the first
lines of its files and warns (`RES-W-MEMORY`) when the estimate exceeds 90 %
of the limit.

Memory grows with the **designed** circuit, not with the number of
parasitic elements: parasitic resistors and capacitors are folded and
aggregated as the file is read. Count roughly 3 KB per designed device for
the whole comparison, plus the capacitance pairs.

## Speed

- Files are read in parallel chunks, also within one large file. Keep the
  largest files **uncompressed**: a gzip file must be decompressed as one
  stream.
- Local disks or fast NFS help: reading 100 GB takes minutes even at 1 GB/s.
- Progress is shown while reading (bytes, chunks, estimated time left) and
  while comparing (stage); every job can be cancelled.
- Results are identical whatever the number of workers.
