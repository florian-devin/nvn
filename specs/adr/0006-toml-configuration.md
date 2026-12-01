# 0006. TOML for human-edited configuration

> Status: Accepted
> Date: 2026-11-26

## Context

Users edit presets, waivers and defaults by hand and commit them next to
their designs for batch runs in CI.

## Decision

Human-edited files (config, presets, waivers) use **TOML**. Machine outputs
(API, JSON export) use JSON.

## Alternatives considered

| Option | Why not |
| --- | --- |
| JSON | No comments; noisy to edit by hand. |
| YAML | Ambiguous typing (`no`, `1e-3`, `0.10`), indentation errors; large parsers. |

## Consequences

- One small, vendored TOML library. (Implemented in M7 as a decoder of
  our own, `internal/toml`, which also keeps the line of every value for
  `file:line` errors; no third-party dependency was needed.)
- Every file carries a `version` key so formats can evolve.
