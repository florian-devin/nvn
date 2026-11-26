# Notes for AI coding agents

- Everything in this repository is written in English (code, comments, UI
  strings, specs, commit messages, pull requests).
- The specification in `specs/` is the source of truth. Read
  `specs/README.md` first, then the spec files for the area you change.
  Update the spec when behaviour changes.
- Work on a branch, commit small coherent steps often, and open a pull request
  to `main`. Follow `CONTRIBUTING.md` for branch names and commit messages.
- nvn must run on Linux with **no internet access**: never add a CDN link,
  remote font, telemetry, update check or any other outbound network call.
  All UI assets (fonts, icons, scripts) are bundled into the binary.
- The `nvn` command opens the UI in Firefox. Target Firefox ESR 115 and later.
- Requirement IDs (`REQ-…`) live in `specs/product/requirements.md`.
