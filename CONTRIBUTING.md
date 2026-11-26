# Contributing to nvn

## Language

Everything committed to this repository is written in **English**: code,
comments, identifiers, user interface strings, specifications, commit messages
and pull request descriptions.

## Spec-first workflow

nvn is developed from its specification in [`specs/`](specs/README.md).

1. A behaviour change starts with a change to the relevant spec file.
2. Small changes may update the spec and the code in the same pull request.
3. Larger changes (new feature, new dialect, new matching rule) get a spec-only
   pull request first, reviewed and merged before implementation.
4. A significant technical choice is recorded as an
   [Architecture Decision Record](specs/adr/README.md).
5. When code implements a requirement, the requirement's status in
   [`specs/product/requirements.md`](specs/product/requirements.md) is updated
   in the same pull request.

## Branches

- `main` is always releasable. Nobody pushes to it directly.
- Work happens on short-lived branches created from `main`:

  | Prefix | Use |
  | --- | --- |
  | `spec/` | specification-only changes |
  | `feat/` | new behaviour |
  | `fix/` | bug fixes |
  | `refactor/` | internal changes without behaviour change |
  | `chore/` | tooling, CI, dependencies |
  | `docs/` | user documentation |

- One branch per topic. Keep branches small enough to review in one sitting
  (as a guide, under ~800 changed lines excluding fixtures and generated files).

## Commits

- Commit often: each commit is one coherent step that builds and passes tests.
- Message format:

  ```
  <area>: <imperative summary, max 72 chars>

  <optional body explaining why, wrapped at 72 columns>
  ```

  `<area>` is a short scope such as `spec`, `parser/spectre`, `compare`,
  `ui/devices`, `cli`, `ci`.

- Do not mix formatting-only changes with behaviour changes.

## Pull requests

- Every change reaches `main` through a pull request.
- The description says **what** changed, **why**, which spec sections and
  requirement IDs are affected, and how it was tested.
- CI must be green: lint, unit tests, golden tests, end-to-end tests, and the
  offline check (see [`specs/architecture/offline-and-packaging.md`](specs/architecture/offline-and-packaging.md)).
- Merge with **squash** unless the commit history is deliberately curated.

## Tests

See [`specs/quality/testing.md`](specs/quality/testing.md). Every parser or
comparison change comes with a fixture under `testdata/` and a test.
