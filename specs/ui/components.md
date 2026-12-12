# UI components

> Status: Draft
> Related: [design tokens](design-tokens.md), [screens](screens/), [ADR-0004](../adr/0004-frontend-stack.md)

Reusable components in `web/src/components/`. Screens compose them; they do
not restyle them. Each component has a short usage note and Vitest tests for
its states.

## Layout and navigation

| Component | Description | Appears in |
| --- | --- | --- |
| `AppHeader` | Logo, product name **nvn**, "Netlist compare" pill, `StepNav`, right-side actions slot. Background `--bg-header`, bottom divider. | All screens |
| `StepNav` | Steps "1 Load & configure" → "2 Results". States: active (raised background, accent number circle), done/linkable (secondary text, outline circle), disabled. | Header |
| `Tabs` | `role="tablist"`; each tab has label + count; active tab bold with 2 px accent underline; arrow-key navigation. | Results |
| `RunLine` | A badge + file + dialect ⇄ B badge + file + dialect, summary pill, meta text. | Results |
| `StaleBanner` | "Options or files changed since this run" + *Re-run*. | Results |
| `Drawer` | Right-side overlay panel (diagnostics, waivers, include tree details), resizable from its left edge (REQ-UI-011). | All |
| `ResizeHandle` | Vertical separator on the edge of a resizable element (`role="separator"`, value in px): drag to resize, arrow keys (Shift: larger steps), Home/End, double-click resets. The width is remembered in the browser (`localStorage`, `nvn.size.<key>`). | Drawers, detail panel, filter rail, source splitter |
| `Dialog` | Modal with title, body, actions; focus trapped; Esc closes. | File browser, save preset, waiver reason, show all caps |

## Inputs

| Component | Description |
| --- | --- |
| `Button` | Variants: `primary` (accent background, `--on-accent` text, bold), `secondary` (transparent, border, primary text), `ghost` (text only), `icon` (square, `aria-label` required). Sizes 46 / 40 / 36 / 32. |
| `Switch` | 40 × 24 track; `aria-pressed`; label and hint text on the left as in the design. |
| `SegmentedControl` | `role="group"`, buttons with `aria-pressed`; active segment `--bg-control-active`, bold. Supports disabled segments with a tooltip reason. |
| `Select` | Native `<select>` styled per design (mono variant for cell names). |
| `UnitInput` | Number input with a unit suffix ("fF", "%"), mono; validates using SPICE suffixes. |
| `QueryBox` | Search icon + input with syntax highlighting, completion list, inline error message, saved-filters menu. Placeholder per view. `/` focuses it. |
| `FacetGroup` / `FacetItem` | Overline title; rows of checkbox + optional marker (dot, square, A/B letter) + label + right-aligned count. "Show all" when more than 8 values. |
| `ParamChip` | Toggle chip: active (accent chip colours) or ignored (dashed border, struck, muted). |
| `RemovableChip` | Mono label + × button (`aria-label="Remove ad"`); `AddChip` dashed "+ Add" opening an inline input with completion. |
| `RangeSlider` | Native range input with accent colour and value label (`±0.5 %`). |
| `PathField` | Path input with server-side completion and *Browse…* button opening `FileBrowserDialog`. |
| `DropZone` | Dashed area; accepts files and folders; shows hover state. |

## Data display

| Component | Description |
| --- | --- |
| `SideCard` | Netlist A/B card: header (side badge, role name, actions), `FileRow`, stats grid, include and diagnostics lines, top-cell select. States: empty, loading, loaded, error. |
| `SideBadge` | Square letter badge A (orange) / B (blue), 28 or 22 px. |
| `FileRow` | File icon, mono file name with ellipsis and full-path tooltip, meta line, `DialectBadge`. |
| `DialectBadge` | Pill with check icon "Eldo · detected"; *assumed* variant in warning colours; click opens dialect selector. |
| `StatCard` | Label with marker, big value with optional "/ total", sub text, optional progress bar. Clickable variant applies a filter. |
| `SummaryPill` | Rounded status pill: identical (accent), differences (warning), topology differs (danger). |
| `StatusBadge` | `≠ Param`, `≠ Nets`, `A only`, `B only`, `Waived`. |
| `DeltaBadge` | Mono, mismatch colours: `+7.1 %`, `−5.0 %`, `+0.84 fF (new)`. |
| `OutlineBadge` | Tiny outline label: `auto-mapped`, `merged ×2`, `unmatched`. |
| `DataTable` | Sticky uppercase header, sortable columns, row selection (inset accent bar), expandable rows, keyboard navigation, footer with "Showing x–y of z" and Previous / Next. Rows come from the server page by page. |
| `DualBar` | Two horizontal bars labelled A and B, widths relative to the visible maximum. |
| `DetailPanel` | Aside with overline title, close button, sections. |
| `Callout` | Icon + text on `--accent-bg` (info) or warning/danger variants. |
| `SourceLines` | Mono block with per-side label (A/B) and highlighted spans for differing values; `file:line` links. |
| `TerminalGrid` | Role / A net / B net grid, `auto-mapped` badges, highlighted mismatching nets. |
| `ParamTable` | Param / A / B / Δ; differing rows highlighted; ignored rows struck. Optional expression columns (A expression, B expression) and an *expression changed* tag for library results. |
| `StatusMatrix` | Items × section pairs grid of status glyphs (`=`, `≠`, `A`, `B`, waived) with colour, sticky first column and header, keyboard navigation between cells; rows come page by page. ([Models screen](screens/models.md#sections-tab)) |
| `CoverageSketch` | Small SVG of bin boxes in the plane of the family's first two dimensions (L × W, or L × NFIN for FinFET), log scale for lengths and widths, linear for counts; a third bounded dimension (NF) gives one sketch per range; unbounded edges drawn open at the plot border; areas covered by one side only hatched. ([Models screen](screens/models.md#detail-panel)) |
| `IncludeTree` | Tree of files with dialect, size, status icon; actions for missing includes. |
| `CodeView` | Virtualised, syntax-highlighted source with line numbers and highlighted ranges. |
| `JobProgress` | Stage list with progress bars, throughput, *Cancel*. |
| `EmptyState` | Icon, sentence, optional action. |
| `Toast` | Transient notice ("Preset saved", "Report written to …"). |
| `Tooltip` | Hover and focus tooltip; used for full paths, raw values and disabled reasons. |
