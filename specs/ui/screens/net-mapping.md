# Screen: Net mapping tab

> Status: Draft
> Related: [matching](../../comparison/matching.md#pairing-methods), [capacitance](../../comparison/capacitance.md#per-net-totals), [resistance](../../comparison/resistance.md)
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
`983` · Unmatched in A `2` · Unmatched in B `5` · Total R outside ±1% `3 / 1,029`.

The resistance card ([resistance per net](../../comparison/resistance.md#reporting))
counts the paired nets whose total resistance is outside tolerance, of
those compared; clicking it writes `routside:true` in the query. When the
analysis is not compared while a side has resistance, the card reads
*Total R: not compared* with the reason below; without any parasitic
resistance it is not shown.

## Table

| Column | Content |
| --- | --- |
| Net A | Name (mono, side-A text colour); `port` / `global` outline badges. |
| Net B | Name (mono, side-B text colour); aliases count badge when folding merged names. |
| Method | Outline badge: `name`, `port`, `user`, `auto-mapped` (topology / tie-break / vote, detail in tooltip), `unmatched` (danger text). An `interchangeable` badge is added for nets in an [interchangeable group](../../comparison/matching.md#interchangeable-groups); the *Interchangeable* card counts and lists them (`group>0`). |
| Pins A / B | Connected device pins per side. |
| Sub-nodes | Number of sub-nodes folded into the net (usually B). |
| Total C, A → B | Per-net total capacitance (mono), with `DeltaBadge`. |
| Total R, A → B | Per-net total parasitic resistance (mono, ohms with a SPICE suffix), with a `DeltaBadge` (or *new*) when the net is outside tolerance and a `waived` outline badge, whose tooltip names the waivers, when a waiver covers it. Empty when neither side has resistance. |

## Detail panel

- Names, method explanation (e.g. "Auto-mapped: 6 of 6 connected devices are
  paired").
- Aliases and folded sub-nodes (first 20, *show all*).
- Connected devices: pin role and device pair with its status badge; links to
  the Devices tab.
- Largest capacitance pairs involving this net; link to the Capacitance tab
  filtered with `net:"<name>"`.
- Total resistance and resistor count per side, Δ, and whether the net is
  outside tolerance (or waived, with the waiver IDs).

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
