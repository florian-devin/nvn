# nvn — quick start

nvn compares two SPICE netlists — for example a schematic netlist and its
post-layout extraction — and shows the differences in Firefox. It runs
entirely on this machine and never uses the network.

## Install

Copy `nvn` to a directory in your `PATH`:

```bash
install -m 755 nvn ~/bin/nvn
```

nvn is a single static executable for Linux (RHEL 8 or later). The user
interface needs Firefox (ESR 115 or later) on the machine where nvn runs.

## Run

```bash
nvn schematic.cir layout_pex.scs
```

nvn prints a link and opens it in Firefox. Press Ctrl+C to stop it.

- `nvn --no-browser` prints the link without opening a browser.
- Without a display (SSH session), nvn prints an `ssh -L` command to reach it
  from your desktop.
- Inside an LSF job, nvn uses the cores allocated to the job:
  `bsub -Is -n 16 -R "span[hosts=1]" nvn A B`. See `nvn help resources`.

`nvn help` lists every option. Batch comparisons for scripts and CI:

```bash
nvn compare sch.cdl pex.dspf --report report.html --json result.json
```

## Documentation

- The user guide is built into nvn: click *Docs* in the interface (it is
  served at `/docs`).
- `share/man/man1/nvn.1` is the man page:
  `install -m 644 share/man/man1/nvn.1 ~/.local/share/man/man1/`.
- `share/completions/` holds completion scripts for bash (`nvn.bash`, to
  `source`), zsh (`_nvn`, to put in a directory of your `fpath`) and tcsh
  (`nvn.tcsh`, to `source`).
- `schema/nvn.result-1.json` is the JSON Schema of `nvn compare --json`.

Third-party components bundled in nvn and their licences are listed in
`THIRD_PARTY_NOTICES.md`.
