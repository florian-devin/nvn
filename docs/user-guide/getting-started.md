# Getting started

## Install

nvn runs on Linux x86_64 and aarch64 (RHEL 8 or later, glibc 2.28 or
later). The full release archive holds `bin/nvn`, the **window runtime**
in `libexec/nvn/` (the engine that draws nvn's own window, so that no
browser is needed), the man page (`share/man/man1/nvn.1`) and completion
scripts for bash, zsh and tcsh (`share/completions/`). Unpack it once, for
example on a shared file system, and link `bin/nvn` from a directory in
your `PATH`:

```bash
tar -C /tools -xJf nvn-1.4.0-linux-amd64.tar.xz
ln -s /tools/nvn-1.4.0-linux-amd64/bin/nvn ~/bin/nvn
```

Keep `bin/` and `libexec/` together: nvn finds the runtime next to its
own executable, through the link. `NVN_RUNTIME` names it when it is
elsewhere. `nvn` alone (the `nvn-cli` archive) works too: batch mode needs
nothing else, and the interface then opens in Firefox (ESR 115 or later).

## Start the interface

```bash
nvn schematic.cir layout_pex.dspf
```

nvn prints what it found (CPU cores, memory limit, the two inputs) and a link
such as `http://127.0.0.1:43127/?t=3f9c…`, then opens the interface in
**its own window**. The link carries a secret token: only you can use this
session. Closing the window, pressing Ctrl+C in the terminal or choosing
*Quit* in the interface stops nvn.

In the window, files are opened and saved on the machine where nvn runs,
through nvn's own file browser. <kbd>Ctrl</kbd>+<kbd>W</kbd> closes a
window, <kbd>Ctrl</kbd>+<kbd>Q</kbd> all of them, <kbd>Ctrl</kbd>+<kbd>+</kbd>
and <kbd>Ctrl</kbd>+<kbd>-</kbd> zoom, <kbd>F5</kbd> reloads.

When the window cannot open (no runtime next to nvn, a runtime of another
version, a display it cannot use), nvn says why in one line and opens
Firefox instead. `--no-window` (or `window = "never"` in the config, or
`NVN_WINDOW=never`) always uses Firefox; `--window` uses only the window.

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
