# 0002. Go engine and server in a single static binary

> Status: Proposed
> Date: 2026-11-26

## Context

- Target machines run Linux, are often air-gapped, and frequently have old
  system libraries (RHEL 7/8) and restricted rights to install software.
- Inputs reach millions of elements; parsing and matching must be fast and
  memory-efficient.
- The tool must start a local web server and embed its UI.

## Decision

Write the engine and the server in **Go**, compiled with `CGO_ENABLED=0` into
a single static executable that embeds the web UI with `go:embed`.

## Alternatives considered

| Option | Why not |
| --- | --- |
| Python | Interpreter version and packages differ per site; installing wheels offline is painful; parsing gigabyte DSPF files in pure Python is too slow. |
| Rust | Comparable performance and single binary, but slower iteration and a smaller pool of maintainers in CAD teams. A valid choice; Go is preferred for simplicity. |
| C++ | Packaging and portability across glibc versions; slower development. |
| Node.js / Deno single binary | Larger binaries, higher memory per element, weaker for CPU-bound graph work. |

## Consequences

- One file to install; no runtime dependency.
- Cross-compilation for amd64 and arm64 from CI.
- Go modules are vendored so the backend can be built offline.
- Hot paths (lexer, interning, refinement) need care to avoid allocations.
