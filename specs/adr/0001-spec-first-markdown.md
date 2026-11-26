# 0001. Specification in Markdown, spec-first workflow

> Status: Accepted
> Date: 2026-11-26

## Context

nvn has many interacting rules (dialect syntax, include resolution, matching,
filtering). They must stay understandable and reviewable as the code grows and
as contributors change.

## Decision

- The specification is a tree of small Markdown files in `specs/`, one topic
  per file, versioned with the code.
- Behaviour changes start with a spec change, reviewed in a pull request.
- Testable rules carry stable requirement IDs (`REQ-…`) referenced by tests.
- Significant technical choices are recorded as ADRs in `specs/adr/`.

## Alternatives considered

- **A single large design document** — hard to review and to keep in sync;
  merge conflicts.
- **Wiki outside the repository** — drifts from the code; not reviewed with
  the change.

## Consequences

- Pull requests touching behaviour include spec diffs.
- The requirement table must be maintained; a CI script checks that every
  `REQ-` ID used in tests exists in the spec.
