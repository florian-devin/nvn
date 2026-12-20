# Screen: Results shell

> Status: Draft
> Related: [Devices](devices.md), [Capacitance](capacitance.md), [Net mapping](net-mapping.md),
> [Subcircuits](subcircuits.md), [Source](source.md), [pipeline summary](../../comparison/pipeline.md#result-summary)
> Design reference: top part of artboards "2 · Device diff" and "3 · Net-pair capacitance"

The frame shared by all result tabs.

## Header

`AppHeader` with step 2 active and step 1 as a link. Right side:

- *Re-run* (secondary). Becomes primary and pulses once when options or input
  files changed since the run.
- *Export report* (primary, download icon) — a menu: *HTML report*, *CSV
  (current view)*, *JSON (full result)* ([exports](../../reports/exports.md)).

## Run line

- A side badge + A entry file (mono) + A dialect; a swap arrow (decorative);
  B side badge + file + dialect.
- `SummaryPill`:
  - identical → accent: "Identical · 1,276 devices";
  - topology matches with differences → warning: "Topology matches · 60
    differences";
  - topology differs → danger: "Topology differs · 75 differences".
- Meta text: "Compared in 1.8 s on 16 workers · tolerance 0.5 % · preset
  "Schematic vs post-layout"" (with "(modified)" when applicable). Hovering shows the
  reduction counts and diagnostics summary.

## Stat cards (Devices tab)

| Card | Value | Sub text | Click applies |
| --- | --- | --- | --- |
| Matched devices (accent dot) | `1,253 / 1,276` + progress bar | — | `status:identical,mismatch` |
| Parameter mismatches (violet square) | `37` | "outside ±0.5 %" | `status:mismatch` |
| Connection mismatches *(added; shown only when > 0)* (amber) | `4` | "terminals on other nets" | `status:conn` |
| Only in A (A letter) | `9` | "missing from candidate" | `status:a-only` |
| Only in B (B letter) | `14` | "added in candidate" | `status:b-only` |
| Net-pair caps differing (capacitor icon) | `12 / 318 pairs` | "5,642 caps merged in B" | opens Capacitance tab |

The Capacitance tab replaces these with its own summary cards
([Capacitance](capacitance.md)).

## Tabs

| Tab | Count shown |
| --- | --- |
| Devices | unwaived differences |
| Capacitance | pairs outside tolerance |
| Net mapping | nets (A side) |
| Subcircuits | cells or instance groups |
| Options | settings that differ (unwaived), warning tone ([Options](options.md)) |
| Side-by-side source | — |

In library mode the tabs and stat cards are those of the
[Models screen](models.md) (REQ-UI-012).

## States

- **Stale result** — `StaleBanner` under the run line when inputs or options
  changed: "Options changed since this run. Results may be out of date." +
  *Re-run*.
- **Running** — `JobProgress` overlay in the content area with stages
  (Loading, Normalising, Reducing, Matching, Diffing) and *Cancel*; the
  previous result remains visible underneath when there is one.
- **Failed** — danger callout with the error and *Back to Load & configure*.

## Implementation notes (M6)

Every tab is enabled; the device stat cards are shown on the Devices tab
only, and the capacitance card opens the Capacitance tab. The fragment
`#/results/<tab>?q=…&sort=…&sel=…` holds the active tab and its view
state (REQ-FLT-004): changing tab and following a cross-link add a
history entry, editing the query, sort or selection replaces it, and
reloading the page restores it once the latest run is loaded. The Load
screen is `#/load`. Keys `1`–`5` switch tabs (`1`–`6` since 1.6, with
the [Options](options.md) tab). The Subcircuits tab shows no
count.

## Implementation notes (1.2 step 5)

A library run (`mode = "libraries"`) shows the tabs Models, Sections,
Subcircuits (only when there are `subckt` rows) and Side-by-side source;
the netlist tabs are hidden and their fragments open the Models tab. The
stat cards of the [Models screen](models.md#stat-cards) show on the
Models tab, and keys `1`–`4` follow the tabs shown. The run line pill
reads "Libraries differ · N differences" or "Identical · N items".

## Implementation notes (M5)

The Devices tab is implemented; the other tabs are shown disabled with
their reason until M6. *Export report* downloads the JSON result (M5); since M7 it
is a menu with the HTML report, the CSV of the current view and the JSON
result ([exports](../../reports/exports.md#implementation-notes-m7)). Stale detection compares the options of the Load screen with
those of the run, and the side generations recorded by the run with the
current ones; tolerance and parameter changes made on the results screen
update the Load screen's options, so they do not make the result stale.
Scope rules are listed under the run line with the excluded paths in a
tooltip.
