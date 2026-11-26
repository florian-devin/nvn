# Interaction and accessibility

> Status: Draft
> Related: [components](components.md), [design tokens](design-tokens.md)

## Language and formatting

- **REQ-UI-001** All UI text is in **English**. Strings live in one module
  (`web/src/strings.ts`) so that wording stays consistent and the UI can be
  translated later.
- Counts use thousands separators (`1,284`). Physical values use engineering
  notation with SPICE suffixes (`420n`, `18.40 fF`). Times are relative
  ("loaded just now", "2 min ago") with the absolute time in a tooltip.

## Keyboard

| Key | Action |
| --- | --- |
| `/` | Focus the query box of the current view |
| `↑` / `↓` | Move the selected row (detail panel follows) |
| `Enter` | Expand the row (capacitance) or move focus into the detail panel |
| `Esc` | Close the detail panel / dialog / drawer, or clear the query box when focused |
| `1`–`5` | Switch results tab (when focus is not in a text field) |
| `n` / `p` | Next / previous difference (Devices and Source views) |
| `Ctrl+Enter` | *Compare netlists* (Load screen) / *Re-run* (Results) |
| `?` | Show the shortcut list |

## Accessibility

- **REQ-UI-002** Interactive elements are real `<button>`, `<a href>`,
  `<input>`, `<select>` with labels; icon-only buttons have `aria-label`
  (e.g. "Swap A and B", "Settings", "Close details").
- Tabs use `role="tablist"`/`tab`/`tabpanel` with `aria-selected` and arrow
  keys; switches and segmented buttons use `aria-pressed` as in the design.
- Tables keep table semantics; paged tables expose `aria-rowcount` and
  `aria-rowindex`.
- **REQ-UI-003** Colour is never the only signal: statuses have text badges,
  sides have letters A/B, deltas have signs.
- Visible focus ring: 2 px `--accent` outline with 2 px offset on every
  focusable element.
- Text contrast ≥ 4.5:1 ([tokens](design-tokens.md#colour)).
- In-table controls are at least 24 × 24 px; other controls at least 32 px.

## Responsiveness

- The tool is designed for desktop screens; the full layout targets ≥ 1280 px
  and remains usable down to 1024 px.
- Below that, flex rows wrap as in the design: the filter rail and the detail
  panel stack above/below the table; the header wraps. Wide tables scroll
  horizontally inside their card. No horizontal page scroll.

## Feedback and states

- Every async action shows progress within 100 ms (skeleton rows, spinner in
  the button, or `JobProgress` for loading/comparing).
- Errors appear next to their cause (field, card, query box) with the
  diagnostic code; unexpected server errors show a dismissible banner with a
  *Copy details* button.
- **REQ-UI-004** The UI never blocks on the server: while a job runs, the
  previous result stays browsable and the job can be cancelled.
- Destructive actions (replace a side, delete a preset or waiver) are
  undoable via a toast for 10 seconds instead of confirmation dialogs.

## Connection to the server

- The UI keeps an SSE connection; if it drops, a banner says "nvn is not
  running anymore" with the command to restart it, and controls are disabled.
- *Quit nvn* (settings menu) stops the server after confirmation.
