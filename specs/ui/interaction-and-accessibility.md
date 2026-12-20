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
| `1`–`6` | Switch results tab (when focus is not in a text field; `1`–`5` before 1.6) |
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

### Resizable panels

- **REQ-UI-011** Panels beside the content MUST be resizable with the
  mouse: the drawers (diagnostics, include tree, side devices, waivers),
  the detail panel (Devices, Net mapping), the filter rail of the Devices
  view and the split between A and B in the side-by-side source. A
  `ResizeHandle` on the panel's edge is dragged (it highlights on hover),
  moved with the arrow keys once focused with Tab, and reset with a double
  click. Sizes are bounded (a drawer between 360 px and the window, the
  detail panel 300–900 px, the rail 180–520 px, side A 15–85 % of the
  source view) and remembered per browser; nothing breaks when storage is
  unavailable. Dialogs are resized from their bottom-right corner (CSS
  `resize`).
- From 1024 px the results layout no longer wraps: a widened panel takes
  width from the table, which scrolls inside its card, but never below
  360 px: the rail and the detail panel are limited to the room the row
  leaves them (window width less the other panel, the gaps and 360 px for
  the table), and a drawer to the window less 48 px. A width remembered on
  a larger screen is shown within that room (its handle reports the shown
  width) and comes back when the window is large enough again. Below
  1024 px the panels wrap as before and the handles are hidden.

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

- The UI keeps an SSE connection; if it drops and nvn no longer answers
  `GET /session`, a banner says "nvn is not running anymore" with the
  command to restart it, and controls are disabled. A dropped stream on a
  busy machine while nvn still answers shows nothing: the stream is opened
  again (by the browser, or by the UI after one second when the browser
  gave up). Until it is open again the UI asks `GET /session` every
  second: a server that is stopping ends the stream and may answer once
  more, and the browser itself retries only after several seconds (5 s in
  Firefox), so the banner shows within about a second of nvn stopping.
- Answers that arrive late never replace newer state: query completion
  lists are dropped once the query was submitted, cleared or edited, and
  the file browser never rewrites its folder field while it has the focus.
- *Quit nvn* (settings menu) stops the server after confirmation.
