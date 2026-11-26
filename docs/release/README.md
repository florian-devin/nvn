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

`nvn help` lists every option.

## Status

This is an early version: it starts the server and the user interface shell.
Netlist parsing and comparison arrive in later versions.

Third-party components bundled in nvn and their licences are listed in
`THIRD_PARTY_NOTICES.md`.
