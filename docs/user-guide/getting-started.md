# Getting started

## Install

nvn is a single static executable for Linux x86_64 and aarch64 (RHEL 8 or
later). Copy it to a directory in your `PATH`:

```bash
install -m 755 nvn ~/bin/nvn
```

The release archive also holds the man page (`share/man/man1/nvn.1`) and
completion scripts for bash, zsh and tcsh (`share/completions/`). The
interface needs Firefox (ESR 115 or later) on the machine where nvn runs.

## Start the interface

```bash
nvn schematic.cir layout_pex.dspf
```

nvn prints what it found (CPU cores, memory limit, the two inputs) and a link
such as `http://127.0.0.1:43127/?t=3f9c…`, then opens it in Firefox. The link
carries a secret token: only you can use this session. Press Ctrl+C in the
terminal, or choose *Quit* in the interface, to stop nvn.

- Without arguments, the interface opens on an empty *Load & configure*
  screen where you choose the two netlists.
- `nvn --run A B` compares as soon as both sides are loaded.
- `nvn --no-browser A B` prints the link without opening a browser.
- Without a display (an SSH session), nvn prints an `ssh -L` command to
  reach the interface from your desktop (see [troubleshooting](troubleshooting.md)).

## The Load & configure screen

Each side (**A** and **B**) takes one or more files or a folder. nvn starts
reading them at once and shows, per side, the files found, their dialect,
the include tree and any problem (a missing include, an unknown statement).
Below the sides, choose a **preset** (*Schematic vs post-layout* by default)
and adjust the options if needed, then press **Compare**.

## The results

The results screen has a summary (topology verdict, device, net and
capacitance counts) and five tabs:

| Tab | Shows |
| --- | --- |
| Devices | Every device pair with its status, parameters and differences. |
| Capacitance | Parasitic capacitance per net pair on both sides. |
| Net mapping | Which A net corresponds to which B net, and how it was found. |
| Subcircuits | Per-cell results, or the virtual hierarchy of a flat side. |
| Source | The two netlists side by side, at the selected device. |

Continue with [reading the results](results.md).
