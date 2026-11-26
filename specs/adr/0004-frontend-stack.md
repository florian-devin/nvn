# 0004. Front-end stack: TypeScript, React, Vite

> Status: Accepted
> Date: 2026-11-26

## Context

The UI needs virtualised tables with up to millions of rows (data paged from
the server), many filter controls kept in sync with a query string, side
panels and a code viewer. It is built once and embedded; there is no runtime
network access.

## Decision

- **TypeScript** (strict mode) for all front-end code.
- **React 18** for components; **Vite** for building to static files.
- **TanStack Virtual** for row virtualisation; tables are hand-written on top
  of it to match the design exactly.
- No CSS framework. Styles use CSS custom properties generated from
  [design tokens](../ui/design-tokens.md) and CSS modules per component.
- Build target: ES2020 and the feature set of Firefox ESR 115.
- Front-end tests: Vitest for units; Playwright (Firefox) for end-to-end.
- API types are generated from the Go definitions; the client never
  hand-writes response shapes.

## Alternatives considered

| Option | Why not |
| --- | --- |
| Svelte / SolidJS | Smaller bundles, but a smaller ecosystem and fewer maintainers familiar with them. |
| Vanilla TypeScript | Too much hand-written state synchronisation for filters, tabs and panels. |
| Component libraries (MUI, Ant) | Fight the custom design; large bundles. |

## Consequences

- Node.js is a build-time dependency only.
- Bundle size budget: ≤ 500 KB of JavaScript gzipped, fonts excluded.
