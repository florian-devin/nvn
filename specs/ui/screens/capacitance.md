# Screen: Capacitance tab

> Status: Draft
> Related: [capacitance analysis](../../comparison/capacitance.md), [results shell](results-shell.md)
> Design reference: artboard "3 · Net-pair capacitance"

## Header area

- **REQ-UI-026** The table MUST take the height of the screen: the title,
  toolbar and summary cards are one line each, a pair is one line, and the
  page scrolls with the column titles and the table footer kept in view (at
  1024 px and wider).
- Title "Capacitance by net pair", with a tooltip: "All capacitors between
  the same two nets are summed into one equivalent C, then A and B are
  compared pair by pair. Internal nets use the auto-mapping from the device
  match."
- Toolbar (right, wrapping):
  - `QueryBox` with placeholder "Filter nets, e.g. BL*";
  - checkbox *Only outside tolerance* (default on);
  - checkbox *Treat `0 / VSS / gnd!` as one* (default on);
  - *Unit* select: fF (default), aF, pF.

## Summary cards

Compact cards, label and value on one line: Net pairs compared `318` · Caps merged (A / B) `198 / 5,642` · Outside ±0.5 %
`12` (mismatch colour) · Total C, A → B `412.6 → 431.9 fF` (mono).

## Table

| Column | Content |
| --- | --- |
| (expand) | 24 px chevron button, `aria-expanded`, label "Show merged capacitors". |
| Net pair | `BL ↔ BLB` (mono, faint arrow). Unpaired nets get an `unmatched` badge. |
| Σ C in A | Value with unit (mono) and "· 3 caps" after it. |
| Σ C in B | Same. |
| (values with a factor) | A row whose values [cannot be evaluated](../../comparison/capacitance.md#values-that-cannot-be-evaluated) shows its numbers and the factor: `3 × number`, `5 × number`, Δ `+67 %`. The unit does not apply. |
| Δ | `DeltaBadge`: `+14.5 %`, `−12.6 %`, `+0.84 fF (new)`. |
| A vs B | `DualBar`: orange A bar and blue B bar, widths relative to the largest value on the page. |

- Default sort by `|Δ|` descending; Σ A, Σ B and net pair are sortable.
- Expanded row (`--bg-header` background), two columns:
  - "A · 3 capacitors → 18.40 fF": list of contributing elements (name, nodes
    as written, model, value), largest first;
  - "B · 214 capacitors → 21.06 fF (top 4 shown)": same, with "+ 210 more ·
    show all" opening a dialog with the full, paged, sortable list. When the
    pair has more contributors than are kept in memory, the dialog first runs
    a re-scan job with a progress bar ("Scanning B for the 214 capacitors of
    BL ↔ BLB…") that can be cancelled;
  - note: "Orientation is ignored (`BL–BLB` ≡ `BLB–BL`). Parasitic sub-nodes
    `BL_3`, `BL_9` are folded into `BL` through the resistor network." —
    generated from the actual folded sub-node names.
- Footer: "Showing 7 of 12 pairs outside tolerance · sorted by |Δ|" and
  *Export CSV*.
- Clicking a capacitor name in an expanded row opens the Devices tab filtered
  on it when it is a designed capacitor, or the Source tab otherwise.

## Implementation notes (M6)

- The view settings live in the URL fragment (`outside=0`, `ground=0`,
  `unit=pF`, `sort=ca:desc`, `sel=<expanded pair>`); the summary cards
  follow the ground-merge setting. Sorting by `|Δ|` compares absolute
  differences in farads, so that new pairs and relative changes order
  together. Rows with a factor come after the rows in farads, ordered by
  their numbers, and scale their *A vs B* bars on their own.
- An expanded row lists the four largest kept contributors per side; *show
  all* opens a dialog with the capacitors 200 per page, sorted by value or
  name. When the pair has more capacitors than `top_contributors`, the
  dialog starts the re-scan job at once and shows its progress with
  *Cancel*; a cancelled scan can be started again with *Scan for all of
  them*. The re-scan result is kept with the run until it is reclassified.
- The note on folded sub-nodes is not shown: sub-node names are not kept
  ([DSPF](../../parsing/dialects/dspf.md)). *Export CSV* downloads
  `capacitance.csv` (M7).
- A designed capacitor opens the Devices tab with `a.path="<name>"` (or
  `b.path`) and the row selected; a parasitic one opens the source tab at
  its line.
