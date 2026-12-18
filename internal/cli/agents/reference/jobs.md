# Sizing nvn jobs

- `nvn estimate A B` reads only the file sizes and the first 64 KiB of
  each file and prints devices, nets, cores, the expected peak memory
  and time (calibrated, not bounds), the memory to request and a `bsub`
  line. `--format json` for scripts. Included files are not
  followed: a netlist made of includes is underestimated.
- nvn uses every core allocated to the job (LSF slots, cgroup quota, CPU
  affinity) and no more; `-j N` sets it. One process: request the cores
  on one host (`span[hosts=1]`).
- Memory limit: --memory-limit, else the cgroup or rlimit. A warning
  RES-W-MEMORY says when the estimate exceeds 90 % of it.
- `--progress json` writes one progress line per stage on standard
  error, and every 5 s: a long run is not a stuck one.
- `nvn help resources` explains how cores and memory are detected.
