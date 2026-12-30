# nvn results for agents

## What --json writes (--json-detail)
- `summary`: counts, settings and at most --max-diagnostics diagnostics;
  no rows. A few kilobytes. Best to decide if anything differs.
- `differences`: only the rows that differ, with their ids. Best default.
- `all` (default): every row, identical ones included. Large: avoid.
`omitted` in the document counts what was left out.

## Views of nvn query
- `devices`: one row per device pair (status, type, names, delta).
- `nets`: nets, ports, capacitance and resistance totals.
- `caps`: capacitance pairs (net to net, net to ground).
- `subckts`: one row per subcircuit instance with its differences.
- `settings`: simulator options and global parameters of both sides
  (name, value A → B; `--id N` adds the delta); `kind:option` or
  `kind:param`.
- `library`: model library rows (with --libraries).
- `diagnostics`: errors and warnings whose code or message contains the
  query (e.g. `INC-E`).
Rows of `devices` and `nets` with a `group` are interchangeable: nothing
tells them from the others of their group, so their pairing is arbitrary.
Do not conclude from it that A's row is B's row; `group>0` lists them.
Without a `status:` clause only differences are listed. Rows are paged
(20, --limit up to 1000). The header says how many rows match, the last
line how to get the next page.

## Statuses
identical, mismatch (values differ), conn (connections differ),
a-only, b-only (unmatched device or setting), waived.

## Exit codes
0 no difference (or none selected by --fail-on), 1 differences
(a differing option or parameter too; `--fail-on topology` ignores it),
2 usage error (CLI-E-…, FLT-E-QUERY), 3 input error (IN-E-…),
4 internal error, 130 interrupted.
