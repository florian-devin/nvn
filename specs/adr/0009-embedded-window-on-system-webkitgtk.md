# 0009. Embedded window on the system WebKitGTK

> Status: Proposed
> Date: 2026-12-15
> Amends: [0003](0003-local-web-ui-in-firefox.md) (Firefox stays the fallback)

## Context

- [ADR-0003](0003-local-web-ui-in-firefox.md) opens the UI in Firefox.
  Some hosts where nvn runs have no Firefox (compute hosts reached through
  LSF with a display, minimal installs), or a Firefox that cannot start
  (profile locked by another host on a shared NFS home, snap confinement).
  The product owner wants `nvn` to open its UI without depending on an
  installed Firefox.
- Constraints that do not change: Linux only, RHEL 8 minimum, x86_64 and
  arm64, no internet at run time or on the build machine of a site
  (REQ-GEN-001…006), a single static `nvn` binary built with
  `CGO_ENABLED=0` and cross-compiled from CI
  ([ADR-0002](0002-go-single-binary.md)), the same UI served by the local
  server.
- WebKitGTK is part of the RHEL 8 and RHEL 9 AppStream repositories
  (`webkit2gtk3`, API 4.0) and is installed with most GNOME desktops,
  since GNOME components depend on it. RHEL 10 no longer ships it in its
  base repositories; `webkitgtk6.0` is in EPEL 10. Debian, Ubuntu and
  Fedora ship API 4.1 and 6.0.

## Options

Sizes are orders of magnitude for linux-amd64 (to be measured in the
implementation pull request for the chosen option).

| Option | Added to the download | Runtime dependencies on the host | Build impact (CGO, cross-compilation, release) | Offline | Verdict |
| --- | --- | --- | --- | --- | --- |
| **A. System WebKitGTK through a `dlopen` helper** (`nvn-window`, Go + purego, embedded in `nvn`) | about 2–4 MB (the helper) | glibc; WebKitGTK 4.1, 4.0 or 6.0 **when present**, else fallback to Firefox | None: `CGO_ENABLED=0` for both programs, no headers, arm64 by cross-compilation; one more `go build` before `nvn` | Yes, with an ephemeral profile and no proxy | **Chosen** |
| B. `webview/webview_go` or Wails (cgo, linked against WebKitGTK) | about 1–5 MB | WebKitGTK linked at build time: `nvn` would not start at all on a host without it | CGO on, `webkit2gtk*-devel` headers on the build host, one sysroot per architecture for arm64, no more static binary | Yes | Rejected: breaks ADR-0002 and gives no fallback; option A gives the same window without cgo |
| C. Chromium Embedded Framework (CEF) bundled | about 100 MB compressed, several hundred MB on disk (`libcef.so`, resources, locales) | GTK 3, NSS, ATK, CUPS, libdrm, Mesa and more, which minimal hosts also lack | CGO and a C++ wrapper, per-architecture CEF builds, release archives ×50, frequent security updates to follow | Yes, but Chromium components must be configured off one by one | Rejected: size, update burden, and it still needs the GTK stack |
| D. Electron | about 100 MB compressed, about 250 MB on disk | Same shared libraries as Chromium (GTK 3, NSS…) plus Node.js inside | A second application (JavaScript main process) next to the Go server, separate packaging per architecture | Yes, with care (auto-update, crash reporter off) | Rejected: two runtimes, size, same host libraries as C |
| E. Tauri | about 5–10 MB | WebKitGTK **4.1**, which RHEL 8 does not ship | Rust toolchain, cgo-like linking, per-architecture builds | Yes | Rejected: does not run on the minimum platform; its engine is the one option A uses directly |
| F. Download a Chromium on first use | 0 in the archive, about 150 MB at first start | Same as C | Download, cache and integrity checks in nvn | **No**: violates REQ-GEN-001/002 and air-gapped hosts cannot download | Rejected |
| G. Ship a Firefox ESR next to nvn (second archive) | about 80 MB compressed, about 250 MB on disk | GTK 3, dbus-glib, X libraries | Repackaging Mozilla builds per architecture, following ESR security releases | Yes, with policies to disable updates and telemetry | Rejected: the same work as C for the browser we already launch; sites that want it can point `NVN_BROWSER` at their own copy |

## Decision

Add option A: `nvn` embeds a small helper, `nvn-window`, that opens a
WebKitGTK window on the session URL using the WebKitGTK library already
installed on the host, loaded at run time with `dlopen`. It is the
default way to open the UI when available; Firefox, then `xdg-open`,
remain the fallback, and `--browser`/`NVN_BROWSER` still take precedence.
The behaviour is specified in [embedded window](../cli/embedded-window.md)
(REQ-CLI-010…020, REQ-UI-021, REQ-UI-022).

Why a separate helper and not `nvn` itself: a static executable cannot
`dlopen` a shared library, and making `nvn` dynamic would tie every mode,
batch included, to the host's C library. The helper is the only
dynamically linked part, needs nothing but glibc to start, and isolates
a WebKit or GTK crash from the server.

## Consequences

- On RHEL 8 and 9 desktops (and other hosts with WebKitGTK) nvn opens
  without Firefox, and without a Firefox profile: no lock on a shared
  NFS home.
- A host with neither WebKitGTK nor Firefox still cannot show the UI
  locally; `--no-browser` with SSH port forwarding remains the answer.
  RHEL 10 hosts need EPEL's `webkitgtk6.0` for the window.
- The UI must work in WebKitGTK 2.38 and later as well as Firefox ESR 115
  and later: the end-to-end suite also runs in Playwright's WebKit.
- One new vendored Go dependency (purego, Apache-2.0) and its notice.
- `nvn` grows by the size of the helper. The build runs one more
  `go build`; cross-compilation and the static `nvn` are unchanged.
- The helper's calls into WebKitGTK and GTK are untyped (`dlsym`):
  every symbol is checked at start-up, and CI runs the window against
  the three WebKitGTK APIs.
- WebKitGTK security updates come from the distribution, not from nvn
  releases.
