# Architecture decision records

An ADR records one significant technical decision: the context, the decision,
the alternatives considered and the consequences. ADRs are immutable once
accepted; a later ADR may supersede an earlier one.

## Index

| ADR | Title | Status |
| --- | --- | --- |
| [0001](0001-spec-first-markdown.md) | Specification in Markdown, spec-first workflow | Accepted |
| [0002](0002-go-single-binary.md) | Go engine and server in a single static binary | Accepted |
| [0003](0003-local-web-ui-in-firefox.md) | Local web UI opened in Firefox | Accepted |
| [0004](0004-frontend-stack.md) | Front-end stack: TypeScript, React, Vite | Accepted |
| [0005](0005-matching-by-partition-refinement.md) | Topology matching by iterative partition refinement | Accepted |
| [0006](0006-toml-configuration.md) | TOML for human-edited configuration | Accepted |
| [0007](0007-streaming-parasitic-reduction.md) | Reduce parasitic elements while parsing instead of storing them | Accepted |
| [0008](0008-model-library-comparison.md) | Model libraries compared by key, in a mode of their own | Accepted |
| [0009](0009-embedded-chromium-window.md) | Embedded window with a bundled Chromium engine (CEF) | Accepted |

## Template

```markdown
# NNNN. Title

> Status: Proposed | Accepted | Superseded by NNNN
> Date: YYYY-MM-DD

## Context
## Decision
## Alternatives considered
## Consequences
```
