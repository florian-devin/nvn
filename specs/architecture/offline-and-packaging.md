# Offline operation and packaging

> Status: Draft
> Related: [security](security.md), [CLI](../cli/nvn-command.md), [ADR-0002](../adr/0002-go-single-binary.md)

nvn is used on design workstations and compute servers that often have **no
internet access**. Offline operation is a hard requirement, not a fallback.

## Runtime requirements

- **REQ-GEN-001** nvn MUST NOT open any outbound network connection at runtime.
  The only sockets are the listening socket of the local server and the
  connections Firefox makes to it.
- **REQ-GEN-002** nvn MUST NOT perform DNS lookups, update checks, telemetry,
  crash reporting or licence checks.
- **REQ-GEN-003** Every asset the UI needs (HTML, JavaScript, CSS, fonts,
  icons, user guide) MUST be embedded in the binary and served by the local
  server. No CDN, no Google Fonts, no remote images.
- **REQ-GEN-004** The server MUST send a Content-Security-Policy that blocks
  every non-local origin:

  ```
  default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline';
  font-src 'self'; img-src 'self' data: blob:; connect-src 'self';
  frame-ancestors 'none'; base-uri 'none'; form-action 'self'
  ```

  `style-src` keeps `'unsafe-inline'` on purpose: components set dynamic
  values through inline `style` attributes (bar widths, virtualised row
  offsets) and the server's own error pages carry an inline style sheet.
  Inline styles cannot run code; scripts stay limited to `'self'`.

- **REQ-GEN-005** nvn MUST have no runtime dependency other than the Linux
  kernel and, for interactive mode, Firefox. No Python, Node, JVM or shared
  library is required. The [embedded window](../cli/embedded-window.md)
  (planned) ships its own engine and libraries in a separate runtime
  directory and needs only glibc ≥ 2.28 and a display (REQ-CLI-013);
  without that runtime, nvn opens Firefox.

## Supported platforms

| Item | Supported |
| --- | --- |
| OS | **RHEL 8 minimum** (and its rebuilds Rocky/Alma 8), RHEL 9 and later; other Linux distributions with kernel ≥ 4.18 are best effort |
| CPU | x86_64 (amd64), aarch64 (arm64) |
| Browser | Firefox ESR 115 or later, including the Ubuntu snap package |
| Embedded window | No browser needed: the full archive ships a Chromium engine (CEF) and its libraries; the host provides glibc ≥ 2.28 and a display — [embedded window](../cli/embedded-window.md#contents-and-host-baseline) |
| Display | The `DISPLAY` of the host where nvn runs (desktop session, VNC/remote desktop, or a display inherited by an LSF job), or headless with SSH port forwarding |

The UI SHOULD also work in recent Chromium-based browsers, but only Firefox is
tested and launched automatically.

## Build

- Backend: Go ≥ 1.24, built with `CGO_ENABLED=0`, `-trimpath`, and the version
  injected with `-ldflags "-X main.version=<semver>"`. The result is a static
  executable.
- Front end: Node.js 22 LTS is needed **only at build time** to compile
  `web/` into `web/dist/`, which the Go build embeds with `go:embed`.
- **REQ-GEN-006** Go dependencies are vendored (`vendor/`) so the backend
  builds without network access. Release source archives include a prebuilt
  `web/dist/` so a full build is possible on an offline machine that has Go
  but not Node. (M1 has no Go dependency outside the standard library; a
  policy test requires `vendor/` as soon as `go.mod` gains one.)
- The front end is embedded from `web/dist/` by the `web` Go package. When it
  was not built, the binary serves a page saying so; release builds always
  include it.
- The [embedded window](../cli/embedded-window.md#build) helper
  (planned) is a second Go program, built with cgo against a pinned CEF
  distribution in a Rocky Linux 8 container on native runners
  (REQ-CLI-014). `nvn` itself keeps `CGO_ENABLED=0` and does not link
  it.
- `make build` builds everything; `make release` builds both architectures
  and the archives below (`scripts/release.sh`), with fixed file order,
  owner and modification time, plus `SHA256SUMS`.

## Fonts and third-party assets

- Fonts used by the design: **Inter** (400/500/600/700) and **JetBrains Mono**
  (400/500), both under the SIL Open Font License 1.1. They are vendored as
  WOFF2 files in `web/public/fonts/` with their licence texts.
- `THIRD_PARTY_NOTICES.md` lists every bundled third-party component with its
  licence. The front-end build generates it from the npm packages whose code
  ends up in the bundle and from the vendored fonts; it is shipped in the
  archive, embedded in the binary at `/THIRD_PARTY_NOTICES.md` and linked
  from *Settings → About*.
- The fonts are the `latin` and `latin-ext` subsets (WOFF2) with their
  `unicode-range`; other characters fall back to the system fonts.

## Deliverables

Two archives per architecture
([embedded window](../cli/embedded-window.md#archives)). The full one, the
default download, holds `nvn` in `bin/` and the window runtime in
`libexec/nvn/` (about 350 MB unpacked, 120 MB compressed with xz, CEF 156):

```
nvn-<version>-linux-amd64.tar.xz
├── bin/nvn                     static binary
├── libexec/nvn/                window runtime: nvn-window, nvn-window-subprocess,
│                               CEF, its libraries, MANIFEST, THIRD_PARTY_NOTICES.md
├── README.md, LICENSE, THIRD_PARTY_NOTICES.md
├── schema/nvn.result-1.json
├── share/man/man1/nvn.1
├── share/completions/
└── share/nvn/agents/           skill for AI agents (SKILL.md, reference/)
```

The `nvn-cli` archive holds `nvn` alone with the same documents:

```
nvn-cli-<version>-linux-amd64.tar.gz
├── nvn                         static binary
├── README.md                   quick start
├── LICENSE
├── THIRD_PARTY_NOTICES.md
├── schema/nvn.result-1.json    JSON Schema of the result
├── share/man/man1/nvn.1        man page
├── share/completions/          nvn.bash, _nvn (zsh), nvn.tcsh
└── share/nvn/agents/           skill for AI agents (REQ-CLI-029)
```

`LICENSE` is the MIT licence of nvn (OQ-10).
The man page and the completion scripts are generated from the option
table of `internal/cli` by `tools/gendocs` when the archive is built,
which also writes the agent skill embedded in the binary to
`share/nvn/agents/`; the
user guide is embedded in the binary and served at `/docs`. Install
them with, for example:

```bash
install -m 644 share/man/man1/nvn.1 ~/.local/share/man/man1/
echo "source $PWD/share/completions/nvn.bash" >> ~/.bashrc   # bash
cp share/completions/_nvn ~/.zfunc/                         # zsh (in fpath)
echo "source $PWD/share/completions/nvn.tcsh" >> ~/.tcshrc   # tcsh
```

Pushing a version tag (`v1.2.3`) runs CI on the tagged commit; once every
job passed, the `publish` job creates the GitHub release of the tag (or
replaces the assets of an existing one) with the archives and
`SHA256SUMS`. The version of the archives comes from the tag
(`git describe --match 'v[0-9]*'`), so tags MUST start with `v`.

Installation is copying `nvn` to a directory in `PATH`. RPM/DEB packages MAY
be added later; they must not add runtime dependencies.

## Offline verification (CI)

- **REQ-GEN-007** CI MUST fail if the built front-end bundle contains a URL
  with a scheme `http`, `https` or `//` other than an allow-list of inert XML
  namespaces (e.g. `http://www.w3.org/2000/svg`).
  `tools/offlinecheck` scans the files the browser interprets (scripts, style
  sheets, HTML, SVG, JSON); licence texts may cite their sources. The build
  removes the scheme of the error-documentation links that React puts in its
  error messages, which are never fetched. An ESLint rule also rejects
  absolute URLs in the front-end sources.
- **REQ-GEN-008** End-to-end tests MUST run the binary and Firefox inside a
  network namespace without external connectivity, and fail if any request
  leaves `127.0.0.1`. `scripts/offline-run.sh` creates the namespace (only
  `lo` up, and it checks that the internet is unreachable); every
  Playwright test also aborts and reports any request to another host.
- A Go test asserts that no package outside `internal/server` and
  `internal/cli` (browser launch) imports `net`, `net/http` or `os/exec`.
  The window helper (`cmd/nvn-window`, planned) is covered too: it imports
  none of them, and `internal/window` neither; the window is started from
  `internal/cli`.
