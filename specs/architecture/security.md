# Security of the local server

> Status: Draft
> Related: [offline and packaging](offline-and-packaging.md), [HTTP API](../api/http-api.md), [CLI](../cli/nvn-command.md)

nvn runs a web server on machines that are often **shared** (compute servers
with many users). Any local user can connect to a loopback port, so the server
must authenticate its own browser session. Netlists are confidential design
data.

## Network binding

- **REQ-GEN-010** The server MUST bind to `127.0.0.1` by default. Binding
  another address requires `--host ADDR --allow-remote`, and nvn prints a
  warning that the session token protects the data but traffic is not
  encrypted.
- The port is chosen by the OS (`:0`) unless `--port` is given.

## Session token

- **REQ-GEN-011** At start-up nvn generates a 256-bit random token
  (`crypto/rand`). The launch URL is `http://127.0.0.1:<port>/?t=<token>`.
- On the first request carrying a valid `t`, the server sets a cookie
  `nvn_session_<id>=<token>; HttpOnly; SameSite=Strict; Path=/` and
  redirects (`303`) to the same URL without `t`, so the token does not stay
  in the address bar or history. `<id>` is a random, non-secret 64-bit
  session ID (16 hex digits) drawn at start-up: cookies are not isolated by
  port, so several nvn processes on one host (or forwarded to one desktop)
  must use different cookie names. A request with an invalid `t` gets `401`
  and no cookie, unless it already carries this session's valid cookie (an
  old link reloaded in an open tab): then the stale `t` is just removed by
  the same redirect.
- The redirect target is the request path cleaned and starting with exactly
  one `/` (backslashes read as slashes), so that `//evil.example/x?t=…`
  cannot send the browser to another origin.
- Tokens are compared in constant time.
- **REQ-GEN-012** Every `/api/*` request and every static request except
  `/favicon.ico` MUST present the cookie or an `Authorization: Bearer <token>`
  header. Otherwise the server answers `401` with a page explaining that the
  link printed by `nvn` must be used (a JSON error `API-E-UNAUTHORIZED` under
  `/api/`).
- The token is printed in the terminal (needed for `--no-browser`) but never
  written to log files.

## Request validation

- **REQ-GEN-013** The server MUST reject requests whose `Host` header names a
  host other than `127.0.0.1`, `localhost` or `[::1]` (DNS-rebinding
  protection), unless `--allow-remote` is set. The port is not checked, so
  that SSH port forwarding to a different local port keeps working.
  Rejected requests get `403` (`API-E-HOST`).
- State-changing requests (every method but `GET`, `HEAD` and `OPTIONS`)
  authenticated by the cookie MUST carry an `Origin` header whose host and
  port equal those of the `Host` header; otherwise `403` (`API-E-ORIGIN`).
  Requests authenticated with the bearer header are exempt: another site
  cannot add that header, so they cannot be forged, and scripts need not
  invent an `Origin`.
- No CORS headers are ever sent. Every response also carries
  `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`,
  `X-Frame-Options: DENY`, `Cross-Origin-Opener-Policy: same-origin` and
  `Cross-Origin-Resource-Policy: same-origin`.
- Static file serving only serves embedded assets; there is no path-based
  access to the file system through static routes.

## File system access

- The engine reads any file the user can read: the user is the only principal.
  The `/api/fs/*` endpoints exist for the file picker and include resolution
  and run with the user's own permissions.
- **REQ-GEN-014** nvn writes only to: its configuration directory
  (`$XDG_CONFIG_HOME/nvn`), its state directory, `~/.local/nvn` (default
  waiver files), its private temporary directory (mode `0700`, removed on
  exit), and export and waiver paths explicitly chosen by the user
  (a server-side export goes through a temporary file next to the
  chosen path, renamed when complete,
  [REQ-API-002](../cli/embedded-window.md#files-no-upload-or-download-in-the-window)).
- Uploaded files (drag-and-drop) are kept in memory up to a configurable size
  (default 256 MiB per side), then spilled to the private temporary directory.

## Untrusted netlist content

Netlists may come from third parties. The engine treats them as data:

- no shell or `eval` of netlist content; `.system`-like statements are ignored
  with a diagnostic;
- the expression evaluator is a pure arithmetic interpreter with limits on
  expression length, nesting depth and recursion through parameters;
- include resolution never follows URLs and refuses to read devices
  (`/dev/*`), FIFOs and sockets;
- **REQ-GEN-015** recursion and size limits (include depth, hierarchy depth,
  line length, number of diagnostics) MUST produce a diagnostic rather than a
  crash or unbounded memory growth.

## Process

- The only child process nvn starts is the browser, executed with an argument
  vector (no shell) — see [CLI](../cli/nvn-command.md#browser-launch) — or,
  once implemented, the [embedded window](../cli/embedded-window.md) helper,
  and its CEF sub-processes. The helper receives the token on stdin,
  never on its command line (REQ-CLI-015); it loads only the session
  origin (REQ-CLI-016), and release builds have no remote debugging port
  (REQ-CLI-022).
- On `SIGINT`/`SIGTERM` the server stops accepting connections, cancels jobs,
  removes its temporary directory and exits. Open connections get at most
  500 ms to finish (browsers keep pre-connected sockets that would otherwise
  delay the exit), then they are closed.
