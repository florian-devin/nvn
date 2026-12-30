# Screen: Devices tab

> Status: Draft
> Related: [results shell](results-shell.md), [parameter diff](../../comparison/parameter-diff.md),
> [query language](../../filtering/query-language.md), [waivers](../../comparison/waivers.md)
> Design reference: artboard "2 · Device diff"

Lists device pairs with their status and differences.

## Layout

Three areas in a wrapping flex row: **filter rail** (≤ 240 px), **table**
(flexible), **detail panel** (≤ 380 px, only when a row is selected; the table
takes the space otherwise).

## Filter rail

1. `QueryBox` — placeholder "Instance, net, model or query"; saved-filters
   menu.
2. **Status** facet — Param mismatch (violet square) · Connection mismatch
   (amber) · Only in A (A) · Only in B (B) · Identical (accent dot, unchecked by
   default) · Waived (grey, unchecked by default). Counts on the right.
3. **Device type** facet — NMOS · PMOS · Resistor · Capacitor · Inductor ·
   Diode / BJT · Subckt instance · Other (types with zero count hidden).
4. **Model** facet *(added)* — top 8 models by count, *Show all*.
5. **Hierarchy** facet *(added)* — top-level instance paths with counts;
   expands one level at a time.
6. **Parameters** — "click to toggle": `ParamChip`s for parameters present in
   the result; active chips are compared, struck chips are ignored. Toggling
   reclassifies statuses ([pipeline](../../comparison/pipeline.md#re-evaluation-without-re-matching)).
7. **Tolerance** — `RangeSlider` 0–10 % (step 0.1) with value label
   `±0.5 %`; reclassifies on release.

## Table

| Column | Content |
| --- | --- |
| Status | `StatusBadge` (`≠ Param`, `≠ Nets`, `A only`, `B only`, `Waived`; nothing for identical). |
| Type | Kind label; model in mono below (`nch_svt`). |
| Instance A → B | A path (side-A text colour) above B path (side-B text colour); `—` when absent; merges shown as `MN_sa3 (m=2)` / `MN41 + MN42`. |
| Connections | A nets in pin order (mono); for `conn` rows the differing nets are highlighted. |
| Difference | Summary text (`w 420n → 450n`, `Not found in B`, `Σw 1.6u → 1.52u (2 merged)`; `Σ` marks a parameter that a [merge](../../comparison/reduction.md#8-merge-series-mos-stacks) summed) + `DeltaBadge`. |

- Default sort: status (`conn`, `mismatch`, `a-only`, `b-only`, `waived`,
  `identical`), then `delta` descending. Headers Status, Type, Instance and
  Difference are sortable.
- A device in an [interchangeable group](../../comparison/matching.md#interchangeable-groups)
  has an `interchangeable` outline badge in the Difference column. When there
  are some, the footer has a button *Interchangeable: 128* that lists them,
  identical pairs included (`group>0 status:…`).
- Selected row: `--bg-selected` and inset 3 px accent bar.
- Footer: "Showing 1–100 of 60 differences" and *Previous* / *Next*. Page size
  100 (50/100/250 in settings).
- Empty result for the query: "No device matches this filter." + *Clear
  filter*. No differences at all: "No differences — all 1,276 devices match
  within ±0.5 %." + *Show identical devices*.

## Detail panel

For the selected pair, top to bottom:

1. Overline "Selected pair", names `MN12 ↔ XI3.M0` (A/B colours), close button.
2. `Callout` with the pairing explanation — e.g. "Matched by connectivity —
   4/4 terminals, same model. Names differ." For one-sided devices: "Not found
   in B. Closest candidate: `MN88x` (3/4 terminals)" with a link that selects
   it.
3. **Source** — `SourceLines`: A line and B line as written, differing values
   highlighted; each line ends with a `file:line` link that opens the
   Side-by-side source tab at that place.
4. **Terminals** — `TerminalGrid` (role, A net, B net); `auto-mapped` badge
   when the net pair was not made by name; mismatching nets highlighted. Nets
   are links to *Net mapping*.
5. **Parameters** — `ParamTable` (param, A, B, Δ). Differing rows
   highlighted; ignored rows struck with "ignored".
6. **Merged from** *(when merged)* — origin elements of each side with their
   values.
7. Actions — *Ignore "w" for this model* (adds a per-model ignore for the
   first differing parameter; menu for others), *Mark as expected*
   ([waivers](../../comparison/waivers.md)), and *Pair with…* or *Unpair*
   ([below](#pairing-devices-by-hand)).

Keyboard: `↑`/`↓` move the selection, `Enter` focuses the panel, `Esc` closes
it, `n`/`p` jump to the next/previous difference.

## Pairing devices by hand

Manual pairs are anchors of matching
([manual device pairs](../../comparison/matching.md#manual-device-pairs)).
They are options of the comparison (`device_map`), so a new pair needs a
new run.

- *Pair with…* is shown for every row that is not a manual pair. It opens
  the **Pair with** dialog for the device of the row: on an `a-only` row,
  or a pair, it picks a device of side B for the A device; on a `b-only`
  row, a device of side A for the B device.
- The dialog lists the devices of the other side with a `QueryBox`
  (a Devices query, see [query language](../../filtering/query-language.md))
  that starts as `status:b-only type:<kind>` (or `status:a-only …`), so
  that the devices no one paired come first; the user may clear it to
  search every device. Only devices of the same kind are listed, since
  other kinds cannot be paired. The closest candidate, when there is
  one, is listed first and selected; a choice that the query no longer
  lists cannot be paired. Each line shows the status, kind, model and path of the
  device and, for a device that is already paired, its current partner
  ("now paired with `MN40`").
- **REQ-UI-020** *Pair and re-run* MUST add the pair to the `device_map`
  of the session's options, removing the entries of the manual pairs
  that used either device, and start a new comparison with those
  options; the new run selects the row of the new pair. *Cancel* changes
  nothing. The new entry is put first, so that it wins over any other
  entry that names one of its devices.
- On a manual pair, the explanation reads "Paired by hand" and *Unpair*
  removes the entry that made the pair, as written (reported on the row,
  see [matching](../../comparison/matching.md#manual-device-pairs)), and
  re-runs; the two devices are then matched as if the entry had never
  existed.
- The manual pairs of the options are listed on the Load screen in the
  options card (one removable chip per pair, and *Clear*), and are saved
  with *Save as preset* like the other options. Choosing a preset that
  has manual pairs takes its pairs; choosing one without keeps the
  current pairs, which belong to the netlists rather than to a preset. Entries that could not be
  applied are reported with `CMP-W-DEVICE-MAP` in the diagnostics.
- The `method` facet and field have the value `manual`
  (`method:manual` lists every manual pair).

## Implementation notes (M7)

*Mark as expected* is shown for rows that are neither identical nor
waived; it asks for an optional reason in a dialog that says which
waivers it creates ([waivers](../../comparison/waivers.md#implementation-notes-m7)).
The panel then says "Marked as expected (w-0001)", or which waivers
cover some parameters of a row that still differs.

## Implementation notes (M6)

`file:line` links open the Side-by-side source tab at that line with the
pair selected; terminal nets open Net mapping filtered with
`a.net="<name>"` or `b.net="<name>"`. The query, sort and selected row
are in the URL fragment.

## Implementation notes (M5)

- The `file:line` of a source line is plain text until the Side-by-side
  source tab exists (M6); *Mark as expected* comes with waivers (M7). Nets are not yet links to *Net mapping* (M6).
- The Hierarchy facet lists first-level instance paths only.
- The Difference column shows the signed relative change of the
  parameter that differs most.
