# External netlists (open-source test corpus)

Real netlists taken from open-source projects, used as parser and comparison
test inputs. They are third-party files: each project folder keeps the
project's `LICENSE`, and `manifest.toml` records for every file its source
repository, commit, original path, size, SHA-256, dialect and purpose.

- Only files under permissive licences (Apache-2.0, MIT, BSD) are committed.
- Files under copyleft licences (here: KLayout-PEX, GPL-3.0) are listed with
  `committed = false`. `tools/fetchcorpus` downloads them on a connected
  machine into `testdata/external-fetched/` (git-ignored), verifying the
  SHA-256. Tests that need them are skipped when they are absent.
- Files are byte-for-byte copies: never edit them. Fixtures derived from them
  (other dialects, injected differences) live in `testdata/compare/`.

See `specs/quality/test-corpus.md` for the policy and how each file is used.
