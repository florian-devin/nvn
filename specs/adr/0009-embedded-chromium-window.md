# 0009. Embedded window with a bundled Chromium engine (CEF)

> Status: Accepted (2026-12-16)
> Date: 2026-12-15
> Amends: [0003](0003-local-web-ui-in-firefox.md) (Firefox becomes the fallback);
> [0002](0002-go-single-binary.md) still holds for `nvn` itself

## Context

- [ADR-0003](0003-local-web-ui-in-firefox.md) opens the UI in Firefox.
  The product owner wants `nvn` to show its UI **without any browser
  installed on the host** (2026-12-15), and accepts cgo for it.
- So the web engine must be shipped with nvn. Nothing can be assumed on
  the host beyond the kernel, glibc and a display: compute hosts reached
  through LSF, minimal installs and hardened images may lack GTK, fonts,
  and the X11, NSS or D-Bus libraries that every browser engine uses.
- Constraints that do not change: Linux, RHEL 8 minimum (glibc 2.28),
  x86_64 and arm64, no network at run time (REQ-GEN-001…004), `nvn`
  usable in batch mode as a single static binary
  ([ADR-0002](0002-go-single-binary.md)), and the same UI served by the
  local server, so that Firefox and SSH port forwarding keep working.
- Chromium's official Linux builds use a Debian sysroot whose glibc is
  pinned to the 2.26 API, so CEF binary distributions run on RHEL 8.
  Firefox's Linux builds also target an old glibc, but need GTK 3 on the
  host.

## Options

Sizes are orders of magnitude for linux-amd64, unpacked / compressed;
the implementation pull request measures the chosen one.

| Option | Size added | What the host must still provide | Build: cgo, architectures, release | Control over the window | Verdict |
| --- | --- | --- | --- | --- | --- |
| **A. CEF (Chromium Embedded Framework), helper in Go + cgo over the CEF C API, private copies of every library** | ~300 MB / ~100 MB | glibc ≥ 2.28 and a display | cgo in the helper only; built in a Rocky Linux 8 container on native amd64 and arm64 runners; pinned CEF binary distribution; second archive | Full: navigation, pop-ups, downloads, dialogs, close and `beforeunload`, switches to turn off every network feature | **Chosen** |
| B. Qt WebEngine (Chromium inside Qt), bundled | ~400 MB / ~150 MB | glibc, a display; Qt's XCB plugin needs several `xcb-util` libraries, also bundled | C++ glue under cgo, Qt built per architecture, LGPL-3 relinking obligations | Full | Rejected: the same Chromium with Qt on top: bigger, harder licence, no Go binding |
| C. Electron, bundled | ~280 MB / ~100 MB | Same libraries as A, bundled likewise | A second application with a JavaScript main process next to the Go server; Node.js runtime shipped for nothing | Full | Rejected: two runtimes for the same engine as A |
| D. Firefox ESR, bundled and started in kiosk mode with a private profile and policies | ~250 MB / ~85 MB | glibc **and GTK 3** with its stack (Pango, Cairo, GDK-Pixbuf, AT-SPI…), to bundle as well | No cgo; repackaging Mozilla builds per architecture; following ESR security releases | Partial: kiosk mode and policies, no API for navigation, dialogs or close confirmation; native GTK file dialogs | Rejected: no embedding API, and bundling the GTK stack is the hardest part of a portable browser. Kept as the plan B if CEF proves impractical |
| E. WebKitGTK, bundled | ~150 MB / ~60 MB | glibc, a display; GTK 3 or 4 and GStreamer to bundle | cgo or `dlopen`; WebKitGTK is not built to be relocated (fixed paths to its helper processes and data) | Full | Rejected: relocating WebKitGTK and its GTK stack is not supported upstream |
| F. System WebKitGTK through a `dlopen` helper (previous revision of this ADR) | ~3 MB | WebKitGTK 4.0/4.1/6.0 installed | None | Full | Rejected: assumes an installed engine, which is what the product owner rules out |
| G. `webview/webview_go`, Wails, Tauri | ~5 MB | WebKitGTK installed (Tauri: 4.1, absent from RHEL 8) | cgo or Rust | Full | Rejected: same assumption as F |
| H. Download a Chromium on first use | 0 in the archive | Network access | Download and cache logic | Full | Rejected: violates REQ-GEN-001/002; air-gapped hosts cannot download |

## Decision

Ship a **CEF-based window** with nvn (option A), specified in
[embedded window](../cli/embedded-window.md) (REQ-CLI-010…023,
REQ-UI-021…023, REQ-API-002):

- a helper, `nvn-window`, written in Go with cgo against the CEF C API,
  running CEF's browser process only;
- a small C program, `nvn-window-subprocess`, as CEF's sub-process
  executable: Chromium forks its zygote and sandboxed processes from it
  without `exec`, and its sandbox needs a single-threaded process, which
  a Go program never is;
- a *window runtime* directory (`libexec/nvn/`) with both programs, a
  pinned CEF minimal distribution and private copies, taken from Rocky
  Linux 8, of every library they link or `dlopen` beyond glibc, with
  their `RUNPATH` written by `patchelf`;
- `nvn` stays static and cgo-free, finds the runtime next to itself, and
  falls back to Firefox (then `xdg-open`) when there is none.

Why a separate helper rather than linking CEF into `nvn`: CEF needs an
executable for its renderer and utility sub-processes; linking it would
make every `nvn` command, batch mode included, depend on 300 MB of
libraries and on cgo; and a crash in the engine would take the server
and its running jobs down with it.

## Consequences

- The UI opens on a host with no browser at all. Firefox, `--browser` and
  `--no-browser` with SSH port forwarding keep working as before.
- The download grows from a few MB to about 100 MB per architecture. A
  second, small archive without the runtime stays available for batch
  use.
- cgo enters the repository, confined to `cmd/nvn-window`. Its CI job
  runs in a Rocky Linux 8 container on native amd64 and arm64 runners;
  `nvn` keeps its cross-compiled, static build.
- nvn becomes responsible for the security updates of a Chromium engine:
  the CEF version is pinned, checked by SHA-256 and updated at least once
  per minor release and sooner for high or critical Chromium fixes that
  matter to a window showing only local pages. The window is restricted
  to the session origin, has no network features, and runs sandboxed
  when user namespaces are allowed.
- With no GTK, there are no native file dialogs: the window relies on the
  server-side file browser and server-side writes that the UI already
  has, plus a path form of the preset import and a preset export
  endpoint (REQ-API-002).
- The UI must work in the runtime's Chromium as well as Firefox ESR 115
  and later; the end-to-end suite also runs in the real window.
- Licences: CEF and Chromium are BSD-style with many third-party
  components, and `libcef.so` links **FFmpeg (LGPL-2.1) statically**.
  The bundled libraries are mostly LGPL or MIT, and NSS is MPL-2.0. The
  runtime ships every notice; the LGPL libraries of `lib/` stay separate
  shared objects that a user may replace; for FFmpeg inside `libcef.so`,
  and for NSS and the LGPL libraries, each release names the exact
  sources (the CEF and Chromium revision with its build configuration,
  the Rocky Linux 8 source RPMs with their versions) and the project
  keeps them available for three years, as the licences require. This
  needs a legal review before the first release with the runtime.

## Risks

- **Chromium raises its glibc floor.** Chromium's official builds target
  the glibc 2.26 API today; the team's hosts have exactly 2.28 (OQ-23).
  If a future Chromium needs more, the runtime check (REQ-CLI-014) fails
  on the CEF update. Then, in order: keep the last compatible CEF while
  it still gets fixes on its branch; build CEF ourselves against a glibc
  2.28 sysroot; fall back to option D (Firefox ESR, which targets an older
  glibc).
- **Security updates.** A window that only shows local pages has a small
  attack surface, but the engine must not age: the nightly freshness
  check fails when the pinned Chromium is more than one major version
  behind the stable channel, and no release is published while it fails
  (REQ-CLI-014).
- **cgo surface.** The CEF C API is large and callback-driven. Pure-Go
  bindings that load `libcef.so` with purego instead of cgo (for example
  the *purego-cef* project) are worth evaluating in step 4 of the
  [roadmap](../roadmap.md); they would remove the C compiler from the
  helper's build, not the C sub-process.
