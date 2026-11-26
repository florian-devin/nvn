# 0003. Local web UI opened in Firefox

> Status: Proposed
> Date: 2026-11-26

## Context

- The UI design is a rich web interface (tables, filters, side panels).
- Firefox (often ESR) is installed on essentially every Linux design
  workstation and compute host, and can be started on the LSF execution host
  with the display inherited by the job.
- The product requirement is that running `nvn` opens Firefox.

## Decision

nvn serves its UI from a local HTTP server on `127.0.0.1` and launches Firefox
on the session URL. The UI is a single-page application talking to a JSON API.

## Alternatives considered

| Option | Why not |
| --- | --- |
| Qt or GTK desktop UI | Adds shared-library dependencies or a large static build; slower UI iteration; the design is HTML. |
| Electron / Tauri | Bundles or requires a browser runtime (Electron ~150 MB; Tauri needs WebKitGTK on the host, often missing on RHEL). |
| Terminal UI | Cannot express the design (tables with side panels, bars, source views). |
| Static HTML report only | No interactivity for large results; filters would run in the browser over the full data set. |

## Consequences

- Must secure a local server on shared machines ([security](../architecture/security.md)).
- Must target Firefox ESR 115 features only.
- Works headless: `--no-browser` prints the URL for SSH port forwarding.
