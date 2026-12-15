# Embedded window

> Status: Draft
> Related: [the nvn command](nvn-command.md#browser-launch), [ADR-0009](../adr/0009-embedded-window-on-system-webkitgtk.md),
> [offline and packaging](../architecture/offline-and-packaging.md), [security](../architecture/security.md),
> [testing](../quality/testing.md#embedded-window-tests)

`nvn` opens its UI in a window of its own, so that a design host without
Firefox can still run the interactive mode. The window is a small helper
program, `nvn-window`, embedded in the `nvn` binary. It loads the
**WebKitGTK** library already installed on the host at run time and shows
the local session URL in a single-purpose window: no address bar, no
profile, no extensions, no network outside the session origin.

The window is an addition, not a replacement. When it cannot run (no
WebKitGTK, too old, no display, helper not built), nvn falls back to the
Firefox launch of [REQ-CLI-003](nvn-command.md#browser-launch) with a
warning. The engine and the server are unchanged: they stay in the static
`nvn` binary ([ADR-0002](../adr/0002-go-single-binary.md)); only the
helper is dynamically linked. The choice of WebKitGTK over a bundled
Chromium, Electron, Tauri or a downloaded browser is recorded in
[ADR-0009](../adr/0009-embedded-window-on-system-webkitgtk.md).

## Choosing how the UI opens

- **REQ-CLI-010** In interactive mode, with a display (REQ-CLI-004) and
  without `--no-browser`, nvn MUST choose how to open the session URL in
  this order:
  1. `--browser CMD`,
  2. environment variable `NVN_BROWSER`,
  3. the embedded window, when it is available (below),
  4. `firefox` found in `PATH`,
  5. `firefox-esr` found in `PATH`,
  6. `xdg-open`, with a warning that neither the window nor Firefox could
     be used,
  7. none: print the URL and a hint.

  Steps 1, 2 and 4 to 7 are those of REQ-CLI-003, unchanged. Once this
  requirement is implemented, REQ-CLI-003 describes the order with
  `window = "never"`.

- **REQ-CLI-011** The window mode is set by, from highest to lowest
  priority: the options `--window` (`always`) and `--no-window`
  (`never`), the environment variable `NVN_WINDOW` (`auto`, `always` or
  `never`), the key `window` of the user config
  ([general settings](../config/presets-and-config.md#general-settings)),
  and the default `auto`.
  - `auto`: the order of REQ-CLI-010.
  - `always`: only the embedded window. `NVN_BROWSER` is ignored (with an
    `info` log line saying so); when the window is unavailable, nvn
    prints why, the URL and the hint of REQ-CLI-012, and keeps running.
  - `never`: step 3 is skipped; the order is that of REQ-CLI-003.
  - `--window` together with `--browser` or `--no-browser`, or
    `--window` together with `--no-window`, is a usage error (exit code
    2). An invalid `NVN_WINDOW` value is a usage error naming the
    variable; an invalid config value is reported like every invalid
    config value (REQ-CFG-002).
  - `--window` and `--no-window` are interactive-only options: using one
    with a sub-command is a usage error.

### Availability

The window is **available** when all of these hold, checked in this
order (the first failure is the reason shown to the user):

| Check | Reason when it fails |
| --- | --- |
| The binary embeds a helper for its architecture | `this nvn build has no embedded window (built without nvn-window)` |
| The helper can be started (below) | `cannot start the window helper: <error>` |
| A supported WebKitGTK library loads (below) | `WebKitGTK was not found (install webkit2gtk3 on RHEL 8/9, libwebkit2gtk-4.1-0 on Debian/Ubuntu)` |
| Its version is at least 2.38 | `WebKitGTK <version> is too old (2.38 or later is needed)` |
| GTK opens the display | `GTK cannot open display <name>: <error>` |

The display check of REQ-CLI-004 runs before any of them: without
`DISPLAY` or `WAYLAND_DISPLAY`, nothing is started.

- **REQ-CLI-012** In `auto` mode, when the window is unavailable or the
  helper fails before it reports that the page has loaded (below), nvn
  MUST fall back to step 4 of REQ-CLI-010 and print one warning line with
  the reason, for example:

  ```
  Window unavailable: WebKitGTK was not found (install webkit2gtk3 on RHEL 8/9, …); opening Firefox.
  ```

  In `always` mode it prints the reason, the URL and
  `Use --no-window to open Firefox instead.` and does not start a
  browser. The check takes at most 5 seconds; a helper that has not
  answered by then is stopped and counts as unavailable
  (`the window helper did not answer within 5 s`).

### Terminal output

The last line of the [start-up output](nvn-command.md#interactive-mode)
names what was opened:

```
Opening the nvn window (WebKitGTK 2.46.5)… press Ctrl+C to stop.
```

or, after a fallback, the warning of REQ-CLI-012 followed by
`Opening Firefox… press Ctrl+C to stop.` as today.

## The helper

### Build and packaging

- **REQ-CLI-013** The helper and its packaging MUST follow these rules:
  - `nvn-window` is a Go program (`cmd/nvn-window`) built with
    `CGO_ENABLED=0`. It reaches GTK and WebKitGTK through `dlopen` and
    `dlsym` with [purego](https://github.com/ebitengine/purego)
    (Apache-2.0, vendored, listed in `THIRD_PARTY_NOTICES.md`). No C
    compiler, header or `-devel` package is needed to build it, and it
    cross-compiles for arm64 like `nvn`.
  - The helper is dynamically linked against the C library only: its
    `DT_NEEDED` entries are `libc.so.6` (and the dynamic loader), and it
    requires no glibc symbol version newer than `GLIBC_2.28` (RHEL 8). Every
    other library is opened at run time.
  - `nvn` stays a static executable built with `CGO_ENABLED=0` and still
    has no runtime dependency (REQ-GEN-005): WebKitGTK is optional.
  - `nvn` embeds the helper built for its own `GOARCH` with `go:embed`
    (`internal/window`), like the front end. A build without it (a plain
    `go build ./cmd/nvn` on a fresh checkout) embeds an empty placeholder
    and reports the first reason of the availability table.
    `make go-build`, `make build` and `scripts/release.sh` always build
    the helper first, and the release script fails when an archive's
    `nvn` has no helper.
  - nvn runs the embedded helper without writing it to a shared place:
    it copies it into an anonymous in-memory file (`memfd_create`,
    sealed against writes) and executes it through `/proc/self/fd/<n>`,
    so a `noexec` `/tmp` does not matter. When that fails (for example
    `vm.memfd_noexec = 2`), it writes it to the private temporary
    directory (mode `0700`, [security](../architecture/security.md))
    and executes it from there. When both fail, the window is
    unavailable.
  - The release archive layout does not change: the helper travels
    inside `nvn`. The archive `README.md` lists the WebKitGTK package of
    each supported distribution.

### Loading WebKitGTK

The helper opens the first library of this list that loads, then the
GTK major version that goes with it, never two GTK versions in one
process:

| Order | WebKitGTK library | API | GTK | Typical package |
| --- | --- | --- | --- | --- |
| 1 | `libwebkit2gtk-4.1.so.0` | 4.1 | `libgtk-3.so.0` | Debian/Ubuntu `libwebkit2gtk-4.1-0`, Fedora `webkit2gtk4.1` |
| 2 | `libwebkit2gtk-4.0.so.37` | 4.0 | `libgtk-3.so.0` | RHEL 8 and 9 `webkit2gtk3` (AppStream) |
| 3 | `libwebkitgtk-6.0.so.4` | 6.0 | `libgtk-4.so.1` | RHEL 10 `webkitgtk6.0` (EPEL), Fedora, recent Debian/Ubuntu |

The helper uses only functions that exist in the three APIs or have a
direct equivalent (for example `gtk_container_add` in GTK 3 and
`gtk_window_set_child` in GTK 4). A missing symbol makes the window
unavailable with the reason `WebKitGTK <version>: missing <symbol>`, never
a crash. The library search follows the normal `dlopen` rules
(`LD_LIBRARY_PATH`, `ld.so.cache`), so a site can point the helper at a
WebKitGTK installed outside the system directories.

### Protocol between nvn and the helper

- nvn starts the helper like the browser today (own process group, no
  shell, stderr to a file in the private temporary directory), with
  stdin and stdout as pipes.
- **REQ-CLI-014** nvn MUST give the launch URL (with its token,
  REQ-GEN-011) to the helper on **stdin**, as the first line, and never
  on the command line or in the environment, so that other users cannot
  read the token in `/proc/<pid>/cmdline` or `/proc/<pid>/environ`.
- The helper writes one JSON object per line on stdout:

  | Message | When |
  | --- | --- |
  | `{"event":"unavailable","reason":"…"}` | A check of the availability table failed; the helper then exits with code 10. |
  | `{"event":"ready","webkit":"2.46.5","api":"4.0"}` | The window is shown and the first page load finished. |
  | `{"event":"failed","reason":"…"}` | The page could not be loaded (web process crash, load error). |
  | `{"event":"closed"}` | The user closed the last window (below). |

- nvn treats the helper as having failed before loading (REQ-CLI-012)
  when it exits, writes `unavailable` or `failed`, or writes nothing
  within 5 seconds.
- Closing stdin asks the helper to close its windows and exit at once,
  without asking the page.

## Window behaviour

- One top-level window, titled with the page title (`document.title`),
  sized to 1440 × 900 or 90 % of the monitor, whichever is smaller, with a
  minimum of 1024 × 640. No toolbar or address bar.
- Keyboard: <kbd>Ctrl</kbd>+<kbd>W</kbd> closes the current window,
  <kbd>Ctrl</kbd>+<kbd>Q</kbd> closes all of them, <kbd>Ctrl</kbd>+<kbd>+</kbd>,
  <kbd>Ctrl</kbd>+<kbd>-</kbd> and <kbd>Ctrl</kbd>+<kbd>0</kbd> zoom,
  <kbd>F5</kbd> and <kbd>Ctrl</kbd>+<kbd>R</kbd> reload. Clipboard
  shortcuts work as in any GTK application.
- The context menu keeps the editing entries (cut, copy, paste, select
  all) and drops navigation and *Inspect element*. The web inspector is
  enabled only when `NVN_WINDOW_DEVTOOLS=1`.
- File inputs (`<input type="file">` on the *Load & configure* screen
  and in *Settings*) open the native GTK file chooser.
- **REQ-CLI-015** The window MUST load only URLs of the session origin
  (`http://<host>:<port>`). A same-origin link that asks for a new tab
  (`target="_blank"`: the user guide, the third-party notices) opens a
  new window of the same helper, sharing its session cookie. Any other
  navigation, redirect or new-window request is refused without loading
  anything, and is written to the helper's error file.
- **REQ-CLI-016** Downloads (exports, preset files) MUST ask for a
  destination with the native GTK save dialog, opened in the user's
  download directory (`XDG_DOWNLOAD_DIR`, else the home directory) with the
  file name the server suggested. A cancelled dialog cancels the
  download; a failed one shows a GTK message dialog with the error.

### Offline and private by construction

- **REQ-CLI-017** The helper MUST NOT add any network traffic or file
  write of its own:
  - it uses an **ephemeral** website data manager: cookies, cache, local
    storage and IndexedDB live in memory only and disappear with the
    helper. Nothing is written in the home directory (REQ-GEN-014),
    which also avoids the locked-profile problem of a shared NFS home;
  - it sets the network proxy mode to *no proxy*, so that no PAC or WPAD
    lookup happens (REQ-GEN-002), and turns off DNS prefetching, spell
    checking, the favicon database and every WebKit feature that may
    fetch from the network on its own;
  - only nvn's own server is ever contacted (REQ-GEN-001), which the
    offline end-to-end tests check (REQ-GEN-008).

  The local storage of the UI (panel sizes, REQ-UI-011) does not survive
  a restart in the window. It does not in Firefox either, since the port
  and so the origin change at every start.

### Rendering

- **REQ-CLI-018** The helper MUST use software rendering by default
  (WebKit hardware acceleration policy *never*, and
  `WEBKIT_DISABLE_DMABUF_RENDERER=1` unless the variable is already
  set), because design hosts are often reached over VNC, remote desktops
  or a display inherited by an LSF job, where GPU paths fail or show a
  blank window. `NVN_WINDOW_GPU=1` lets WebKit decide.
- The WebKit web process sandbox (bubblewrap) is left at the default of
  each API: off for 4.0 and 4.1, always on for 6.0. When the web process
  cannot start, the helper reports `failed` with WebKit's message, and
  `auto` mode falls back to Firefox.
- **REQ-UI-021** The UI MUST work in WebKitGTK 2.38 and later, besides
  Firefox ESR 115 and later: it uses no web platform feature that one of
  them lacks without a fallback.

## Lifecycle

- **REQ-CLI-019** When the user closes the last window (window manager
  close button, <kbd>Ctrl</kbd>+<kbd>W</kbd> on the last one,
  <kbd>Ctrl</kbd>+<kbd>Q</kbd>), the helper MUST first ask the page
  (`webkit_web_view_try_close`, which fires `beforeunload`), then report
  `closed` and exit with code 0. nvn then stops as if *Quit nvn* had been
  chosen (REQ-CLI-005), unless another tab (for example one opened
  through SSH port forwarding) still holds an event stream 1 second after
  the window's own stream closed; in that case nvn keeps running and the
  idle timeout applies.
- **REQ-UI-022** While a load or comparison job runs, the UI MUST register
  a `beforeunload` handler, so that closing the window (or a Firefox tab)
  asks for confirmation; it removes the handler when no job runs.
- **REQ-CLI-020** When nvn stops (Ctrl+C, `SIGTERM`, *Quit nvn*, idle
  timeout), it MUST close the helper's stdin, then send `SIGTERM` to the
  helper's process group after 1 second and `SIGKILL` after 2 seconds,
  so that no window outlives the server. After *Quit nvn* the window
  closes instead of showing "nvn has stopped."
- When the helper exits with an error or a signal after `ready`, nvn
  prints a warning with the exit status and the URL
  (`The nvn window closed unexpectedly (signal SIGSEGV). The session is
  still running: open <url>`), keeps running, and the idle timeout
  applies. It does not restart the helper.

## Options and environment

| Option or variable | Meaning |
| --- | --- |
| `--window` | Open the UI only in the embedded window (`window = "always"`). |
| `--no-window` | Never use the embedded window (`window = "never"`). |
| `NVN_WINDOW` | `auto` (default), `always` or `never`. |
| `NVN_WINDOW_GPU` | `1`: let WebKit use hardware acceleration (REQ-CLI-018). |
| `NVN_WINDOW_DEVTOOLS` | `1`: enable the web inspector in the window. |
| `window` (user config) | `auto`, `always` or `never` ([general settings](../config/presets-and-config.md#general-settings)). |

## Not in scope

- A bundled browser engine: hosts without WebKitGTK keep using Firefox
  ([ADR-0009](../adr/0009-embedded-window-on-system-webkitgtk.md)).
- Printing, find in page (<kbd>Ctrl</kbd>+<kbd>F</kbd>), a tab bar and
  window state saved between sessions.
- Windows and macOS.
