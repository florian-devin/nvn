# Design tokens

> Status: Draft
> Related: [components](components.md), [interaction and accessibility](interaction-and-accessibility.md), [screens](screens/)

The UI follows the reference design (three screens: *Load & configure*,
*Device diff*, *Net-pair capacitance*). This file extracts its visual
language into tokens. Implementation: `web/src/styles/tokens.css` defines one
CSS custom property per token; components never use raw colour or size
values.

The design's working title "SpiceLens" is not used: the product name shown
everywhere in the UI is **nvn** (decision OQ-01).

## Theme

- v1 ships the **dark theme** of the design only. Tokens are semantic so that a
  light theme can be added later by redefining them.

## Colour

### Surfaces and borders

| Token | Value | Use |
| --- | --- | --- |
| `--bg-canvas` | `#0E1014` | Page background; inputs and code blocks inside cards |
| `--bg-header` | `#12151B` | App header; expanded table row |
| `--bg-surface` | `#161920` | Cards, panels, tables, search box |
| `--bg-raised` | `#1C2029` | File row, dialect chips, active step |
| `--bg-selected` | `#1F2330` | Selected or expanded table row |
| `--bg-control-active` | `#262B36` | Active segment, removable chips, progress track |
| `--bg-toggle-off` | `#343A47` | Switch track when off |
| `--border` | `#2A2F3A` | Card, input and button borders |
| `--border-divider` | `#232833` | Header bottom, section and table-head dividers |
| `--border-row` | `#20242D` | Table row separators, bar tracks |
| `--border-strong` | `#3A4150` | Dashed drop zone, step circle, outline badges |

### Text and icons

| Token | Value | Use |
| --- | --- | --- |
| `--text-primary` | `#E6E8EC` | Body text, values |
| `--text-secondary` | `#9AA3B2` | Labels, hints, counts, inactive tabs |
| `--text-muted` | `#8A92A1` | Ignored / struck values, "+ N more" |
| `--text-code` | `#C5CBD6` | Monospace content, secondary buttons |
| `--icon-faint` | `#5A6272` | Separators, arrows, decorative icons only |

### Accent (brand)

| Token | Value | Use |
| --- | --- | --- |
| `--accent` | `#4FD1A5` | Primary buttons, active tab underline, switches on, checkboxes, matched marker |
| `--on-accent` | `#0E1014` | Text and icons on `--accent` |
| `--accent-text` | `#7FE0BE` | Links, "+ Add", detected badge text |
| `--accent-text-hover` | `#A8EDD5` | Link hover; callout text |
| `--accent-bg` | `#15302A` | Detected badge, info callout |
| `--accent-chip-bg` | `#1D3A32` | Active parameter chip |
| `--accent-chip-border` | `#2F5D4F` | Active chip border, "+ Add" dashed border |

### Sides

| Token | Value | Use |
| --- | --- | --- |
| `--side-a` | `#F5A05A` | Side A letter, A bars, A labels |
| `--side-a-bg` | `#3A2A1C` | Side A badge, "A only" badge |
| `--side-a-text` | `#F5B97F` | Side A instance names |
| `--side-b` | `#6AA8FF` | Side B letter, B bars |
| `--side-b-bg` | `#1C2A40` | Side B badge, "B only" badge |
| `--side-b-text` | `#8DBDFF` | Side B instance names, "B only" text |

### Statuses

| Token | Value | Use |
| --- | --- | --- |
| `--mismatch` | `#C29BFF` | Parameter-mismatch marker |
| `--mismatch-text` | `#D3B8FF` | "≠ Param" badge, deltas |
| `--mismatch-bg` | `#2A2240` | Mismatch and delta badges, highlighted values |
| `--mismatch-strong-text` | `#E2D2FF` | Highlighted value inside source lines |
| `--mismatch-row` | `#221D33` | Differing row in the parameter table |
| `--warning` | `#F5C46A` | "Topology matches · N differences" pill; connection mismatch |
| `--warning-bg` | `#33291A` | Same, background |
| `--danger` *(added)* | `#FF8F87` | "Topology differs" pill, error diagnostics |
| `--danger-bg` *(added)* | `#3A1E1E` | Same, background |
| `--neutral-badge-bg` *(added)* | `#262B36` | "Waived" badge (text `--text-secondary`) |

Tokens marked *(added)* do not exist in the design and cover states it does
not show. Every text/background pair above has a contrast ratio of at least
4.5:1, except `--icon-faint` which is decorative only.

## Typography

- **Inter** (400, 500, 600, 700) for the interface; fallback `system-ui,
  sans-serif`.
- **JetBrains Mono** (400, 500) for names, nets, values, paths and source;
  fallback `monospace`.
- Both are bundled as WOFF2 ([offline](../architecture/offline-and-packaging.md#fonts-and-third-party-assets)).

| Token | Size / weight / tracking | Use |
| --- | --- | --- |
| `--type-display` | 30 / 700 / −0.02em | Load screen title |
| `--type-title` | 22 / 700 / −0.01em | Results view title |
| `--type-stat` | 26 / 700 / −0.02em | Stat card value |
| `--type-stat-sm` | 20 / 600–700 | Side stats, summary cards |
| `--type-heading` | 16 / 600 | Card headings, brand (700, −0.01em) |
| `--type-lead` | 15 / 400, line-height 1.5 | Intro paragraph |
| `--type-body` | 14 / 400 | Default |
| `--type-control` | 13 / 400–600 | Buttons, inputs, table cells, tabs counts |
| `--type-small` | 12 / 400–600 | Hints, meta, badges |
| `--type-overline` | 11 / 600 / +0.08em uppercase | Section labels ("MATCHING", "STATUS") |
| `--type-table-head` | 11 / 600 / +0.06em uppercase | Table headers |
| `--type-micro` | 10 / 700 | A/B bar labels, tiny badges |
| `--mono-lg` / `--mono-md` / `--mono-sm` / `--mono-xs` | 14 / 13 / 12 / 11 | File names / inputs / cells / sub-labels |

## Spacing, radius, size

| Token group | Values |
| --- | --- |
| Spacing | 2, 4, 6, 8, 10, 12, 14, 16, 18, 20, 22, 24, 28, 32, 40, 56 px |
| Page padding | 32 px horizontal; header 14 px × 32 px |
| Radius | pill 999; panel 14; stat card 12; file row and primary CTA 10; search and query box 9; buttons, inputs, selects 8; chips and small buttons 6; delta badge 5; tiny badge 4; inline highlight 3 |
| Control heights | primary CTA 46; selects 42; query box and filter inputs 40; small inputs 38; header buttons 36; icon buttons 32–36 |
| Switch | 40 × 24 track, 18 px knob, 3 px inset |
| Markers | status dot 8; step circle 20; side badge 28 (cards) / 22 (run line); logo 26 |
| Borders | 1 px; selected row: inset 3 px `--accent` left shadow; active tab: 2 px `--accent` underline |

## Layout grids

| Area | Rule |
| --- | --- |
| Load screen | Centered, `max-width: 1240px`, padding 40/32/56, vertical gap 28 |
| Side cards | `repeat(auto-fit, minmax(340px, 1fr))`, gap 20 |
| Options columns | `repeat(auto-fit, minmax(320px, 1fr))`, separated by `--border-divider` |
| Stat cards | `repeat(auto-fit, minmax(190px, 1fr))`, gap 12 (capacitance: 200 px) |
| Results body | Flex row with wrap, gap 20: filter rail `1 1 220px` (max 240), table `999 1 560px`, detail panel `1 1 340px` (max 380) |

## Motion

Hover and state transitions of 120 ms ease-out on colour and background only;
none when `prefers-reduced-motion: reduce`.

## Icons

Inline SVG, stroke style (1.4–2 px, round caps), sized 12–18 px, coloured with
`currentColor` or the token of their context. Set used by the design: logo
(rounded square with waveform), chevron, gear, file, check, swap (vertical and
horizontal), upload, download, search, warning triangle, capacitor, graph
(matched by connectivity), close, arrow-right. Icons live in one `Icon`
component; decorative icons are `aria-hidden`.
