# Screen: Net mapping tab

> Status: Draft
> Related: [matching](../../comparison/matching.md#pairing-methods), [capacitance](../../comparison/capacitance.md#per-net-totals)
> Design reference: not designed; follows the Devices and Capacitance tabs.

Shows how every net of A was paired with a net of B, and which nets have no
counterpart.

## Layout

Same structure as the Capacitance tab: title + description, toolbar, summary
cards, table; selecting a row opens a detail panel on the right as in the
Devices tab.

- Title "Net mapping"; description "Ports and globals are anchored by name;
  other nets are paired through the devices connected to them."
- Toolbar: `QueryBox` ("Filter nets, e.g. WL<*>"), *Method* facet as a
  `SegmentedControl` with counts (All · By name · Auto-mapped · Unmatched),
  checkbox *Ports and globals only*.

## Summary cards

Nets paired `1,031 / 1,036` · Anchored by name or port `48` · Auto-mapped
`983` · Unmatched in A `2` · Unmatched in B `5`.

## Table

| Column | Content |
| --- | --- |
| Net A | Name (mono, side-A text colour); `port` / `global` outline badges. |
| Net B | Name (mono, side-B text colour); aliases count badge when folding merged names. |
| Method | Outline badge: `name`, `port`, `user`, `auto-mapped` (topology / tie-break / vote, detail in tooltip), `unmatched` (danger text). |
| Pins A / B | Connected device pins per side. |
| Sub-nodes | Number of sub-nodes folded into the net (usually B). |
| Total C, A → B | Per-net total capacitance (mono), with `DeltaBadge`. |

## Detail panel

- Names, method explanation (e.g. "Auto-mapped: 6 of 6 connected devices are
  paired").
- Aliases and folded sub-nodes (first 20, *show all*).
- Connected devices: pin role and device pair with its status badge; links to
  the Devices tab.
- Largest capacitance pairs involving this net; link to the Capacitance tab
  filtered with `net:"<name>"`.

## Implementation notes (M6)

- The method segments write a `method:` clause (By name =
  `anchor-name,anchor-port,anchor-user`, Auto-mapped =
  `topology,tie-break,partial,vote`); the query stays the single source of
  truth. *Ports and globals only* is a view setting (`ports=1`).
- The *Sub-nodes* column counts the names merged into the net on both
  sides (aliases and folded sub-nodes); the aliases badge of Net B counts
  those of side B.
- The detail panel lists the first 50 connected device pairs; the Devices
  link uses `a.net="<name>"` (`b.net` for a B-only net). The largest
  capacitance pairs are the ten largest pairs of the net without ground
  merging; the Capacitance link opens `net="<name>"` with every pair shown.
