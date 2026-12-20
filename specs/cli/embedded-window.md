# Embedded window

> Status: Implemented (released in v1.4.0, 2026-12-17)
> Related: [the nvn command](nvn-command.md#browser-launch), [ADR-0009](../adr/0009-embedded-chromium-window.md),
> [offline and packaging](../architecture/offline-and-packaging.md), [security](../architecture/security.md),
> [testing](../quality/testing.md#embedded-window-tests)

`nvn` opens its UI in a window of its own, drawn by a **Chromium engine
shipped with nvn** (the Chromium Embedded Framework, CEF). The design
assumption is a host with **no browser and no web engine installed**: no
Firefox, no Chromium, no WebKitGTK, and possibly no GTK, no fonts and no
X11 client libraries. The host only has to provide the Linux kernel, the
GNU C library and a display to draw on.

The window is a separate program, `nvn-window`, written in Go with cgo
against the CEF C API, with a small C executable for CEF's
sub-processes. Both ship with every library they need in the nvn
*window runtime*, a directory of the release archive. The engine and the
server are unchanged: they stay in the static `nvn` binary built with
`CGO_ENABLED=0` ([ADR-0002](../adr/0002-go-single-binary.md)), so batch
mode keeps working on hosts where only `nvn` was copied. When the window
cannot run, nvn falls back to the browser launch of
[REQ-CLI-003](nvn-command.md#browser-launch) with a warning. The choice of
CEF over the other ways to embed or bundle a browser is recorded in
[ADR-0009](../adr/0009-embedded-chromium-window.md).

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
  - `--window` together with `--browser`, `--no-browser` or
    `--no-window` is a usage error (exit code 2). An invalid
    `NVN_WINDOW` value is a usage error naming the variable; an invalid
    config value is reported like every invalid config value
    (REQ-CFG-002).
  - `--window` and `--no-window` are interactive-only options: using one
    with a sub-command is a usage error.

### Availability

The window is **available** when all of these hold, checked in this
order (the first failure is the reason shown to the user):

| Check | Reason when it fails |
| --- | --- |
| A window runtime is found (below) | `no window runtime next to nvn (install the full nvn archive, or set NVN_RUNTIME)` |
| Its version is the one this `nvn` was built for | `window runtime <version> does not match nvn <version>` |
| The runtime is complete (its manifest lists every file with its size) | `window runtime is incomplete: <file>` |
| The helper starts (dynamic loader, glibc version) | `cannot start the window helper: <error>` |
| CEF initialises and opens the display | `the window engine cannot open display <name>: <error>` |
| nvn listens on `127.0.0.1` or `::1` (checked by nvn before it starts the helper, and by the helper) | `the window opens only an nvn listening on 127.0.0.1 or ::1 (see --host)` |

The display check of REQ-CLI-004 runs before any of them: without
`DISPLAY` or `WAYLAND_DISPLAY`, nothing is started.

The runtime is looked up, in this order, in the directory named by
`NVN_RUNTIME`, in `<dir>/../libexec/nvn/` and in `<dir>/nvn-runtime/`,
where `<dir>` is the directory of the `nvn` executable with symbolic
links resolved. So the archive can be unpacked once on a shared file
system and `bin/nvn` linked from any directory in `PATH`.

- **REQ-CLI-012** In `auto` mode, when the window is unavailable or the
  helper fails before it reports that the page has loaded (below), nvn
  MUST fall back to step 4 of REQ-CLI-010 and print one warning line with
  the reason, for example:

  ```
  Window unavailable: no window runtime next to nvn (install the full nvn archive, or set NVN_RUNTIME); opening Firefox.
  ```

  In `always` mode it prints the reason, the URL and
  `Use --no-window to open a browser instead.` and does not start a
  browser. A helper that has not reported within the start-up timeout
  is stopped and counts as unavailable (`the window did not open within
  15 s; see NVN_WINDOW_TIMEOUT`). The timeout is 15 seconds by default
  and is set by `NVN_WINDOW_TIMEOUT` or the config key `window_timeout`
  (a duration), for runtimes on a slow NFS file system.

### Terminal output

The last line of the [start-up output](nvn-command.md#interactive-mode)
names what was opened:

```
Opening the nvn window… press Ctrl+C to stop.
```

or, after a fallback, the warning of REQ-CLI-012 followed by
`Opening Firefox… press Ctrl+C to stop.` as today. In `always` mode the
reason is printed as `The nvn window cannot open: <reason>.`, followed by
`Open the URL above. Use --no-window to open a browser instead.` `-v`
(log level `info`) adds a `window` log line with the CEF and Chromium
versions and the sandbox mode, with the reason when it is `off`; nvn
then also prints `Note: the nvn window runs without Chromium's sandbox
(<reason>); see the troubleshooting guide.` (REQ-CLI-019). When the
window closes, nvn
prints `The nvn window was closed.` and stops, or `The nvn window was
closed; another tab is still connected.` and keeps running.

The helper's stdout and stderr go to `window.log` in nvn's private
temporary directory, and its private directories to `window/` there;
both are removed when nvn exits. When the helper exits with an error
after `ready`, nvn prints the last 5 lines of `window.log` after its
warning, since the file goes with the directory.

## The window runtime

### Contents and host baseline

```
nvn-<version>-linux-<arch>/
├── bin/nvn                       static engine and server (unchanged)
└── libexec/nvn/                  window runtime
    ├── nvn-window                helper: CEF browser process (Go + cgo, CEF C API)
    ├── nvn-window-subprocess     CEF sub-process executable (C, single-threaded)
    ├── libcef.so                 Chromium Embedded Framework, stripped
    ├── libvk_swiftshader.so, vk_swiftshader_icd.json, libvulkan.so.1
    │                             and every other library of CEF's Release/ (libEGL.so and
    │                             libGLESv2.so in the versions that ship them; CEF 156 does not)
    ├── *.pak, icudtl.dat, v8_context_snapshot.bin, locales/en-US.pak
    ├── lib/                      private copies of every other shared library
    ├── gio-modules/              empty: no GIO module of the host is loaded
    ├── fonts/                    fallback fonts and fonts.conf
    ├── MANIFEST                  version, CEF and Chromium versions, files and sizes
    ├── BUILDINFO                 CEF archive and SHA-256, build image, every package of the build container
    └── THIRD_PARTY_NOTICES.md    CEF, Chromium and bundled library licences
```

- **REQ-CLI-013** The window MUST run on a host that provides only the
  following, and nothing else (no browser, web engine, GTK, X11 client
  library, font or font configuration):
  - Linux kernel ≥ 4.18 and glibc ≥ 2.28 (RHEL 8; the team's hosts have
    exactly 2.28, OQ-23) for its architecture,
    with its own libraries: `libc.so.6`, `libm.so.6`, `libdl.so.2`,
    `libpthread.so.0`, `librt.so.1`, `libresolv.so.2`, the dynamic loader,
    and the name-service modules (`libnss_*.so.2`) that glibc loads for
    the host's `nsswitch.conf`;
  - a display: an X server reachable through `DISPLAY` (local, VNC,
    remote desktop, or the display inherited by an LSF job), or a Wayland
    compositor through `WAYLAND_DISPLAY`.

  Every other library that the runtime needs is a private copy in the
  runtime, whether it is linked (`DT_NEEDED`) or opened at run time with
  `dlopen`, which `ldd` does not show:
  - linked: NSS and NSPR, GLib, D-Bus, ATK and AT-SPI, X11 and XCB
    libraries, `libxkbcommon`, `libdrm`, `libgbm`, `libwayland-client`,
    fontconfig, FreeType, expat, ALSA, CUPS where still linked,
    `libstdc++` and `libgcc_s` for the helper;
  - opened at run time: the NSS modules `libsoftokn3.so`,
    `libfreebl3.so`, `libfreeblpriv3.so` and `libnssckbi.so`;
    SwiftShader (`libvk_swiftshader.so` and its ICD file) and
    `libvulkan.so.1`, which Chromium loads even with `--disable-gpu`
    (from CEF, else from Rocky Linux); `libEGL.so` and `libGLESv2.so`
    when the CEF version ships them.

  The build writes the search path into every ELF file of the runtime
  with `patchelf`: `RUNPATH=$ORIGIN:$ORIGIN/lib` on every ELF file at the
  top level (the executables, `libcef.so` and the other CEF libraries,
  whose `dlopen` calls by name then also search the runtime),
  `RUNPATH=$ORIGIN` on each library of `lib/`; no file has a `DT_RPATH`. Libraries are
  never found through `LD_LIBRARY_PATH`, so a different version installed
  on the host is neither needed nor used. The CEF `chrome-sandbox` setuid
  helper is not shipped (REQ-CLI-019).
- Fonts: the UI uses the web fonts embedded in `nvn` (REQ-GEN-003).
  `fonts/` holds a small fallback set (DejaVu Sans and DejaVu Sans Mono)
  and a `fonts.conf`, set as `FONTCONFIG_FILE`, so that text outside the
  bundled subsets still renders on a host without fonts. Its
  `<cachedir>` is in the private temporary directory. System fonts
  (`/usr/share/fonts`) are added when they exist.
- `MANIFEST` is a text file:

  ```
  nvn-window-runtime 1
  version 1.4.0
  arch amd64
  cef 143.0.10+g1234567+chromium-143.0.7499.110
  chromium 143.0.7499.110
  file 1302 locales/en-US.pak
  file 1186304 nvn-window
  ```

  The first line names the format; `version` is the nvn version the
  runtime was built for, then the architecture, the CEF and Chromium
  versions, and one `file SIZE PATH` line per regular file of the
  runtime but `MANIFEST` itself (paths relative, with `/`, sorted).
  Lines starting with `#` are comments. The runtime holds no symbolic
  link. `internal/window` reads and checks it; `tools/winruntime` writes
  it when the runtime is built.
- `THIRD_PARTY_NOTICES.md` of the runtime names the CEF archive and the
  CEF and Chromium versions with the CEF licence, and for every file of
  `lib/` and `fonts/` its Rocky Linux package, source RPM and licence,
  followed by the licence texts of those packages.
- The runtime is read-only at run time and can live on a shared,
  read-only file system. Everything CEF writes at run time goes to the
  private temporary directory of the session (REQ-CLI-017).
- Size, measured with CEF 156 (Chromium 156.0.8078.149) and recorded
  in [packaging](../architecture/offline-and-packaging.md#deliverables):
  356 MB unpacked on amd64 and 448 MB on arm64 (`libcef.so` stripped),
  about 122 MB each as `tar.xz`.

### Build

- **REQ-CLI-014** The runtime MUST be built reproducibly and checked:
  - CEF is a pinned binary distribution of the CEF project (*minimal*
    distribution, stable channel) for `linux64` and `linuxarm64`, named
    with its version and SHA-256 in `third_party/cef/cef.lock`. A build
    whose download does not match the checksum fails.
    `cef.lock` holds `key = "value"` lines: `cef_version`,
    `chromium_version`, `linux64_file`, `linux64_sha256`,
    `linuxarm64_file`, `linuxarm64_sha256`, and the freshness exception
    (`exception_reason`, `exception_date`, `exception_accepted_by`).
    `scripts/runtime/cef-lock.sh` writes it for the newest stable version
    that has both distributions (checking the SHA-1 of the CEF index
    before recording the SHA-256); `scripts/runtime/fetch-cef.sh`
    downloads and checks one archive.
  - `nvn-window` is built with `CGO_ENABLED=1` against the CEF C API
    headers of that distribution, and `nvn-window-subprocess` with the C
    compiler, in a **Rocky Linux 8 container**, on a native runner of
    each architecture (no cross-compilation), so that they need no glibc
    symbol version newer than `GLIBC_2.28`. The private libraries come
    from the Rocky Linux 8 packages installed in that same container,
    for the same reason.
  - The Go package that uses cgo and the CEF headers (`cmd/nvn-window`)
    builds only with the `cef` build tag, so that `go build ./...` and
    `go test -race ./...` work on a machine without CEF.
  - A check fails the build when, in a minimal Rocky Linux 8 container
    without X11, GTK, fonts or any of the bundled libraries, `ldd` on an
    ELF file of the runtime reports a missing library, when one of them
    lacks its `RUNPATH`, when a library of the run-time list above is
    missing, or when an ELF file requires a glibc symbol version above
    2.28. The smoke tests also check what is actually loaded
    ([embedded window tests](../quality/testing.md#embedded-window-tests)).
  - `nvn` itself is still built with `CGO_ENABLED=0`, cross-compiled,
    and does not link CEF; it learns the expected runtime version at
    build time (`-ldflags -X`).
  - `scripts/runtime/build.sh VERSION` (`make runtime`) builds the
    runtime of the machine's architecture with Docker: the build
    container (`scripts/runtime/builder.Dockerfile`, Rocky Linux 8.10
    with the libraries above, `patchelf` from EPEL) runs
    `scripts/runtime/build-helper.sh`, which builds `nvn-window` (with
    the host's Go toolchain mounted read-only) and
    `nvn-window-subprocess` against the CEF headers and `libcef.so`, once
    for the runtime and once with the `window_test` tag for the check
    below, then `scripts/runtime/bundle.sh`, which copies CEF (never
    `chrome-sandbox`), the `dlopen` list, then every library that `ldd`
    shows for an ELF file of the runtime, recursively, sets the
    `RUNPATH`, adds the fonts and notices and writes the `MANIFEST`;
    `scripts/runtime/check.sh` then runs the check in a bare
    `rockylinux:8.10-minimal` container without network (the minimal
    image has no `find`: `winruntime elfs` lists the ELF files, and the
    check fails when it checks none). A negative test runs the same check
    on a copy of the runtime without `libnss3.so`, once in full and once
    with the loader check alone, and fails the build if either passes.
    Then `scripts/runtime/helper-check.sh` runs the helper in the same
    bare container, against Xvfb in another container
    (`scripts/runtime/xvfb.Dockerfile`) that shares only its socket
    directory and its shared memory, with `nvn --no-browser` serving the
    page: the helper must report `ready` with `--remote-debugging-port`
    on its command line, open no debugging port, and exit with code 0
    when its stdin closes. The same run with the `window_test` helper
    must find the port open, which proves the check sees one
    (REQ-CLI-022).
    Both images are pinned by digest; the packages of the build
    container come from the Rocky Linux 8.10 repositories, and their
    exact versions are recorded in `BUILDINFO` and the notices. Every
    library at the top level that still has a symbol table is stripped. The workflow
    `Window runtime` runs it on native amd64 and arm64 runners and keeps
    the runtime as an artifact.
  - The CEF version is kept current: the nightly job compares
    `cef.lock` with the CEF stable channel and fails when the pinned
    Chromium major version is more than one behind (about four weeks).
    An nvn release is not published while that check fails, unless
    `cef.lock` records an exception: the reason (for example, no newer
    CEF passes the runtime check because Chromium raised its glibc
    floor, see [ADR-0009](../adr/0009-embedded-chromium-window.md#risks)),
    the date and who accepted it. An exception holds for one release and
    is reviewed again for the next.
- A machine without network access builds `nvn` and the helper from the
  source archive when given the CEF distribution named in `cef.lock`
  (`CEF_DIST=/path/to/cef_binary_….tar.xz`) and the Rocky Linux 8
  packages; without them it builds `nvn` only (REQ-GEN-006 is unchanged
  for `nvn`).

### Archives

| Archive | Contents | Use |
| --- | --- | --- |
| `nvn-<version>-linux-<arch>.tar.xz` | `bin/nvn`, the window runtime, man page, completions, schema, notices | Default download: interactive and batch use. |
| `nvn-cli-<version>-linux-<arch>.tar.gz` | The current archive: `nvn` and its documents, no runtime | Batch use, CI, hosts where a browser is used through `--browser` or SSH port forwarding. |

`scripts/release.sh` builds both, from the runtimes that the CI built and
checked for the same version (`NVN_RUNTIME_AMD64`, `NVN_RUNTIME_ARM64`),
and fails when a runtime, or its copy in the full archive, does not pass
`winruntime check` for that version and architecture.
`NVN_RELEASE_CLI_ONLY=1` builds the `nvn-cli` archives alone, for local
builds; such a set is not published. The CI builds the runtime on every
pull request, so the release job always has one.

## Protocol between nvn and the helper

- nvn starts the helper like the browser today (own process group, no
  shell, stdout and stderr to a file in the private temporary directory,
  since Chromium writes its own messages there), with stdin as a pipe
  and a second pipe as file descriptor 3 for the messages below. It
  passes on the command line only the path of the private temporary
  directory. The helper sets the Chromium switches of REQ-CLI-017 and
  REQ-CLI-018 itself, and CEF is initialised with
  `command_line_args_disabled`, so no switch can be added from outside
  (REQ-CLI-022).
- **REQ-CLI-023** nvn MUST start the helper with a private environment:
  `HOME`, `XDG_CONFIG_HOME`, `XDG_CACHE_HOME`, `XDG_DATA_HOME` and
  `TMPDIR` point to sub-directories of the private temporary directory,
  so that nothing Chromium, NSS (`~/.pki/nssdb`), fontconfig
  (`~/.cache/fontconfig`) or GLib writes reaches the user's home
  (REQ-CLI-017, REQ-GEN-014). `DISPLAY`, `WAYLAND_DISPLAY`,
  `XDG_RUNTIME_DIR`, `LANG`, `LC_*` and `TZ` are kept; `XAUTHORITY` is
  kept, or set to the user's real `~/.Xauthority` when unset and that
  file exists, so that the X server still accepts the window.
  `GIO_MODULE_DIR` points to the runtime's empty `gio-modules/`,
  `GSETTINGS_BACKEND` is `memory`, `FONTCONFIG_FILE` points to the
  runtime's `fonts.conf`, and `DBUS_SESSION_BUS_ADDRESS` is removed.
  `NVN_WINDOW_GPU` and `NVN_WINDOW_DEVTOOLS` are kept when set. Every
  other variable is dropped.
- **REQ-CLI-015** nvn MUST give the launch URL (with its token,
  REQ-GEN-011) to the helper on **stdin**, as the first line, and never
  on the command line or in the environment, so that other users cannot
  read the token in `/proc/<pid>/cmdline` or `/proc/<pid>/environ`. CEF
  sub-processes never receive it either.
- The helper writes one JSON object per line on file descriptor 3:

  | Message | When |
  | --- | --- |
  | `{"event":"unavailable","reason":"…"}` | A check of the availability table failed; the helper then exits with code 10. |
  | `{"event":"ready","cef":"…","chromium":"…","sandbox":"namespace"}` | The window is shown and the first page load finished. With `"sandbox":"off"`, `reason` says why (`user namespaces disabled`, `user namespaces restricted by AppArmor`, `user namespaces unavailable`). |
  | `{"event":"failed","reason":"…"}` | The page could not be loaded (renderer crash, load error). |
  | `{"event":"closed"}` | The user closed the last window (below). |

- nvn treats the helper as having failed before loading (REQ-CLI-012)
  when it exits, writes `unavailable` or `failed`, or writes nothing
  within the start-up timeout.
- Closing stdin asks the helper to close its windows and exit at once,
  without asking the page.
- The helper's command line is `nvn-window PRIVATE_TMP_DIR`; it finds the
  runtime from its own path and reads the CEF and Chromium versions it
  reports from the `MANIFEST`. CEF's root cache directory and its log
  file (`cef.log`) are in the private temporary directory. It reads
  `NVN_WINDOW_GPU` and `NVN_WINDOW_DEVTOOLS` from its environment, so the
  private environment of REQ-CLI-023 keeps these two when they are set.
  URLs written to its error file have their query removed (the launch
  URL's query holds the token).
- `ready` needs the first page to load with an HTTP status below 400 (a
  refused token shows a 401 page). After `ready`, a load error or a
  renderer crash is only written to the error file; before `ready`, it is
  reported as `failed` and the helper closes its windows and exits.
- Closing stdin while CEF shuts down (the user closed the last window and
  nvn is stopping) does nothing more: the helper still exits with code 0.

## Window behaviour

- One top-level window, titled with the page title (`document.title`),
  sized to 1440 × 900 or 90 % of the screen, whichever is smaller, with a
  minimum of 1024 × 640. No toolbar or address bar. With `DISPLAY` set
  the window uses Chromium's X11 backend; with only `WAYLAND_DISPLAY`,
  its Wayland backend.
- The window can be resized, maximised and minimised like any other
  window. (CEF's C API answers *no* for a window delegate callback left
  unset, so the helper sets `can_resize`, `can_maximize` and
  `can_minimize`.)
- The window shows nvn's logo, not Chromium's: the window icon (32 px)
  and the application icon (128 px) are the logo of the UI
  (`web/public/favicon.svg`) rendered to PNG and embedded in the helper.
  Its `WM_CLASS` (and Wayland app id) is `nvn`.
- The title bar and the window border are drawn by the window manager.
  On X11 the helper sets `_GTK_THEME_VARIANT` to `dark` on the window
  before showing it, which window managers with GTK themes (Mutter,
  Metacity, Marco, Muffin…) follow with the dark variant of their theme;
  a window manager that ignores the hint keeps its own colours. The
  window and the page background are the UI's canvas colour before the
  page paints, and the UI sets dark scroll bars (`scrollbar-color`).
- Keyboard: <kbd>Ctrl</kbd>+<kbd>W</kbd> closes the current window,
  <kbd>Ctrl</kbd>+<kbd>Q</kbd> closes all of them,
  <kbd>Ctrl</kbd>+<kbd>+</kbd>, <kbd>Ctrl</kbd>+<kbd>-</kbd> and
  <kbd>Ctrl</kbd>+<kbd>0</kbd> zoom, <kbd>F5</kbd> and
  <kbd>Ctrl</kbd>+<kbd>R</kbd> reload. Clipboard shortcuts work (X11
  selections or the Wayland clipboard).
- The context menu keeps the editing entries (cut, copy, paste, select
  all) and drops navigation, *Save as*, *Print* and *Inspect*. The
  developer tools open only when `NVN_WINDOW_DEVTOOLS=1`
  (<kbd>Ctrl</kbd>+<kbd>Shift</kbd>+<kbd>I</kbd>), in a window of their
  own; while they are open, closing the last nvn window does not count as
  closing the window (REQ-CLI-020) until they are closed too.
- **REQ-CLI-016** The window MUST load only URLs of the session origin
  (`http://<host>:<port>`). A same-origin link that asks for a new tab
  (`target="_blank"`: the user guide, the third-party notices) opens a
  new window of the same helper, sharing its session cookie. Any other
  navigation, redirect, pop-up or new-window request is refused without
  loading anything, and is written to the helper's error file.

### Files: no upload or download in the window

The host may have no GTK and no desktop portal, so the window has no
native file chooser or save dialog. Since the window runs on the host
that holds the files, the UI uses the server-side file browser and
server-side writes instead.

- **REQ-UI-023** In the embedded window (the server tells the UI through
  the session, `client = "window"`), the UI MUST NOT rely on a browser
  file chooser, a download or drag and drop from outside the page:
  - inputs are chosen with the path field and the server-side file
    browser (REQ-IN-002), which are already the preferred way; the drop
    zone and the upload choice are hidden;
  - exports are written with `POST /runs/{run}/export` to a path chosen
    in nvn's file browser in *save* mode (folder, file name, overwrite
    confirmation), and the UI shows the absolute path written;
  - preset import and export, and every other file input or download
    link of the UI, use the same file browser and a server-side form
    of their endpoint (REQ-API-002).

  nvn gives the helper the launch URL with `client=window` next to the
  token. When the token is valid, the server moves the mark, like the
  token, into a cookie (`nvn_client_<session id>`, `HttpOnly`,
  `SameSite=Strict`) and removes it from the address bar; `GET /session`
  answers `client = "window"` to requests that carry that cookie and
  `"browser"` to every other. The mark lives in the window's in-memory
  profile only, so a Firefox tab of the same session (for example
  through SSH port forwarding) keeps uploads and downloads. The
  end-to-end suite runs once more with the mark on every launch URL
  (`NVN_E2E_CLIENT=window`), in Firefox and in Chromium.

  The file browser in *save* mode shows the folder, its files and a file
  name field; clicking a file takes its name, and an empty name lets the
  server use the default name of the file in that folder. When the file
  exists, the server answers `409 API-E-EXISTS` with the path in
  `details.path`, and the UI asks before it sends the request again with
  `overwrite`. After the write the UI shows the absolute path. The next
  save starts in the folder of the last one.
- **REQ-API-002** Every UI action that reads or writes a file MUST have
  a server-side form that takes a path on the host:
  - `POST /presets/import` keeps its body (`file_name`, `content`,
    `overwrite`) and also accepts `{ "path", "overwrite" }`, in which case
    the server reads the file itself (`400 CFG-E-PRESET-FILE` when it
    cannot);
  - new `POST /presets/{name}/export` (`path`, `overwrite`) writes the
    file that `GET /presets/{name}` downloads (`409` when the file exists
    and `overwrite` is false);
  - `POST /runs/{run}/export` already exists.

  They follow REQ-GEN-014 (writes only to the path the user chose) and
  answer the absolute path (`{ "path" }`). The `path` of a write is an
  absolute file path, or an existing folder, in which case the file gets
  its default name there (the name a download would have). Errors:
  `400 API-E-PATH` for a relative path, a missing folder or a path that
  is not a regular file, `409 API-E-EXISTS` (with `details.path`) when
  the file exists and `overwrite` is false. A symbolic link is followed:
  the file it points to is written and the link stays. The data is
  written to a temporary file in the same folder (`.<name>.nvn-*`), which
  replaces the chosen path only once it is complete: a write that fails
  part-way (disk full, I/O error) removes the temporary file and leaves
  the chosen path as it was, an overwritten file included. A replaced
  file keeps its permissions; a new one gets mode `0644`. Without
  `overwrite` the temporary file is hard-linked to the path, so a file
  that appeared in the meantime is not replaced (file systems without
  hard links: checked just before the rename).
- As a safety net, the helper cancels any file chooser or download that
  still reaches it and writes it to its error file; the end-to-end tests
  fail when that happens.

### Offline and private by construction

- **REQ-CLI-017** The window MUST NOT add any network traffic or file
  write of its own:
  - CEF runs with an in-memory profile (empty cache path): cookies,
    cache, local storage and IndexedDB disappear with the helper, and
    nothing is written in the home directory (REQ-GEN-014, with the
    private environment of REQ-CLI-023). Its remaining scratch files
    (shared memory, sockets, NSS and fontconfig databases) live in the
    private temporary directory; crash dumps are disabled;
  - it runs with `--no-proxy-server` (no PAC or WPAD lookup,
    REQ-GEN-002), and with background networking, component updates,
    Safe Browsing, metrics and crash reporting, spell-check dictionary
    downloads, translation, DNS prefetching, domain reliability, media
    router and every other Chromium feature that may contact a remote
    host turned off;
  - no host name or IP address but the session's own is ever resolved
    or connected to (`--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE
    <host>`, where `<host>` is `127.0.0.1` or `::1`, with `[::1]` too;
    the rule also applies to IP literals, which is why the window is only
    used on those two addresses, see the availability table): the packet capture of the smoke tests found Chromium's component
    updater contacting `update.googleapis.com` and `clients2.google.com`
    in spite of `--disable-component-update`;
  - only nvn's own server is ever contacted (REQ-GEN-001), which the
    offline end-to-end tests check (REQ-GEN-008).

  The local storage of the UI (panel sizes, REQ-UI-011) does not survive
  a restart in the window. In Firefox it survives only with a fixed
  `--port`, since otherwise the port, and so the origin, change at every
  start. Settings that must persist are kept by the server in the user
  config, not in the browser.

### Rendering and sandbox

- **REQ-CLI-018** The window MUST use software rendering by default
  (`--disable-gpu`), because design hosts are often reached over VNC,
  remote desktops or a display inherited by an LSF job, where GPU paths
  fail or show a blank window, and because the runtime bundles no GPU
  driver. `NVN_WINDOW_GPU=1` lets Chromium use the host's GPU when the
  host provides the drivers. Audio is muted and no audio device is
  opened (`--disable-audio-output`, `--mute-audio`).
- **REQ-CLI-019** The window MUST use Chromium's namespace sandbox when
  the kernel allows unprivileged user namespaces (the case on the team's
  hosts, OQ-22). Chromium forks its zygote and sandboxed processes from
  the sub-process executable without `exec`, and the sandbox requires a
  single-threaded process, which a Go program never is: CEF's
  `browser_subprocess_path` therefore names `nvn-window-subprocess`, a C
  program that only calls `cef_execute_process`; Go runs only in the
  browser process. When the kernel does not allow unprivileged user
  namespaces (a common setting on hardened or LSF hosts), or when a child
  process cannot create one (a container's seccomp profile, which no
  sysctl shows), the helper runs without the
  renderer sandbox, writes the reason to its error file
  (`sandbox: off (user namespaces disabled)`) and in the `ready` message,
  and nvn logs it and prints a one-line note (above). It never uses a setuid
  sandbox helper. Running without the sandbox is acceptable here because
  the window only ever loads nvn's own pages (REQ-CLI-016) under the
  Content-Security-Policy of REQ-GEN-004.
- **REQ-UI-021** The UI MUST work in the Chromium version of the
  runtime and in Firefox ESR 115 and later: the end-to-end suite runs in
  both, and in the real window
  ([embedded window tests](../quality/testing.md#embedded-window-tests)).

## Lifecycle

- **REQ-CLI-020** When the user closes the last window (window manager
  close button, <kbd>Ctrl</kbd>+<kbd>W</kbd> on the last one,
  <kbd>Ctrl</kbd>+<kbd>Q</kbd>), the helper MUST first ask the page
  (CEF `try_close_browser`, which fires `beforeunload`), then report
  `closed` and exit with code 0. nvn then stops as if *Quit nvn* had been
  chosen (REQ-CLI-005), unless another tab (for example one opened
  through SSH port forwarding) still holds an event stream 1 second after
  the window's own stream closed; in that case nvn keeps running and the
  idle timeout applies. The window's stream closes with its renderer,
  so nvn counts the second from the helper's exit, and waits at most
  5 seconds after `closed` for that exit. An exit code other than 0 after
  `closed` is not reported as a crash.
- **REQ-UI-022** While a load or comparison job runs, the UI MUST register
  a `beforeunload` handler, so that closing the window (or a Firefox tab)
  asks for confirmation; it removes the handler when no job runs.
- **REQ-CLI-021** When nvn stops (Ctrl+C, `SIGTERM`, *Quit nvn*, idle
  timeout), it MUST close the helper's stdin, then send `SIGTERM` to the
  helper's process group (CEF sub-processes included) after 1 second and
  `SIGKILL` after 3 seconds, so that no window or CEF process outlives
  the server. Whenever the helper itself has exited (at start-up, after a
  crash, or after `closed`), nvn gives what is left of its process group
  1 second, then sends it `SIGKILL`; once nvn has seen the group empty,
  it never signals it again, so that a later process reusing the id is
  never hit. After *Quit nvn* the window closes instead of showing
  "nvn has stopped."
- The launch code (process start, pipes, signals) lives in
  `internal/cli` with the browser launch; `internal/window` holds the
  runtime lookup, the `MANIFEST` check and the message parser, and
  imports neither `os/exec` nor `net` (policy test of
  [offline and packaging](../architecture/offline-and-packaging.md#offline-verification-ci)).
- When the helper exits with an error or a signal after `ready`, nvn
  prints a warning with the exit status and the URL
  (`The nvn window closed unexpectedly (signal SIGSEGV). The session is
  still running: open <url>`), keeps running, and the idle timeout
  applies. It does not restart the helper. A renderer crash alone makes
  the helper show a page with a *Reload* button instead of exiting.

## Test hooks

- **REQ-CLI-022** The helper MUST accept test switches (remote debugging
  on a loopback port for Playwright, close after the first load) only
  when it was built with the `window_test` build tag. Release builds do
  not have the tag and initialise CEF with `command_line_args_disabled`,
  and a release check fails when the shipped helper opens a debugging
  port given `--remote-debugging-port`, because a debugging port would
  let any local user drive the window and read the session. The test
  switches are `--remote-debugging-port=N` (CEF's debugging port on the
  loopback interface) and `--close-after-load`, given after the private
  temporary directory; a release helper ignores every argument after it.

## Options and environment

| Option or variable | Meaning |
| --- | --- |
| `--window` | Open the UI only in the embedded window (`window = "always"`). |
| `--no-window` | Never use the embedded window (`window = "never"`). |
| `NVN_WINDOW` | `auto` (default), `always` or `never`. |
| `NVN_RUNTIME` | Directory of the window runtime, when it is not next to `nvn`. |
| `NVN_WINDOW_TIMEOUT` | Start-up timeout of the window (default `15s`; config key `window_timeout`). |
| `NVN_WINDOW_GPU` | `1`: let Chromium use the host's GPU (REQ-CLI-018). |
| `NVN_WINDOW_DEVTOOLS` | `1`: allow the developer tools in the window. |
| `window` (user config) | `auto`, `always` or `never` ([general settings](../config/presets-and-config.md#general-settings)). |

## Not in scope

- Printing, find in page (<kbd>Ctrl</kbd>+<kbd>F</kbd>), a tab bar and
  window state saved between sessions.
- Hardware video decoding, audio, WebGL and WebGPU: the UI uses none.
- Windows and macOS.
