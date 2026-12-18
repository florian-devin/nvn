# nvn — quick start

nvn compares two SPICE netlists — for example a schematic netlist and its
post-layout extraction — and shows the differences in its own window. It
runs entirely on this machine and never uses the network.

## Install

There are two archives per architecture:

- `nvn-<version>-linux-<arch>.tar.xz` (the default): `bin/nvn` and the
  **window runtime** in `libexec/nvn/`, the engine that draws nvn's own
  window, so that no browser is needed. Unpack it once, for example on a
  shared file system, and link `bin/nvn` from a directory in your `PATH`.
  Keep `bin/` and `libexec/` together: nvn finds the runtime next to its
  own executable, through the link.

  ```bash
  tar -C /tools -xJf nvn-<version>-linux-amd64.tar.xz
  ln -s /tools/nvn-<version>-linux-amd64/bin/nvn ~/bin/nvn
  ```

- `nvn-cli-<version>-linux-<arch>.tar.gz`: `nvn` alone, for batch use and
  CI, or where the user interface is opened in Firefox (ESR 115 or later)
  or through SSH port forwarding:

  ```bash
  install -m 755 nvn ~/bin/nvn
  ```

nvn is a static executable for Linux (RHEL 8 or later). The window
runtime needs glibc 2.28 or later and a display.

## Run

```bash
nvn schematic.cir layout_pex.scs
```

nvn prints a link and opens its window (or Firefox, without the window
runtime). Press Ctrl+C to stop it.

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
- `share/nvn/agents/SKILL.md` tells an AI agent how to drive nvn, in a
  few lines (`nvn help agents` prints it too); point your agent to it or
  copy the folder into its skills directory.

Third-party components bundled in nvn and their licences are listed in
`THIRD_PARTY_NOTICES.md`; those of the window runtime (CEF, Chromium and
the libraries it bundles) in `libexec/nvn/THIRD_PARTY_NOTICES.md`.
