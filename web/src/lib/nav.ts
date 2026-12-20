/**
 * Navigation state in the URL fragment (REQ-FLT-004): the screen, the
 * active results tab and that tab's view state (query, sort, selected row
 * and tab-specific keys), e.g. "#/results/capacitance?q=BL*&sort=delta:desc".
 */

export const tabIds = [
  "devices",
  "capacitance",
  "nets",
  "subckts",
  "settings",
  "source",
  "models",
  "sections",
] as const;
export type TabId = (typeof tabIds)[number];

/** The tabs of a netlist run, in order (digit keys 1–6). */
export const netlistTabs: readonly TabId[] = [
  "devices",
  "capacitance",
  "nets",
  "subckts",
  "settings",
  "source",
];

/**
 * The tabs of a library run (REQ-UI-012): Subcircuits lists the
 * macro-model cells and shows only when there are cells.
 */
export function libraryTabs(cells: boolean): readonly TabId[] {
  return cells ? ["models", "sections", "subckts", "source"] : ["models", "sections", "source"];
}

/** View state of one tab: string keys such as q, sort, sel. */
export type ViewState = Record<string, string>;

export interface Nav {
  screen: "load" | "results";
  tab: TabId;
  view: ViewState;
}

export function isTab(s: string): s is TabId {
  return (tabIds as readonly string[]).includes(s);
}

/** Parses a fragment; unknown fragments give the results Devices tab. */
export function parseHash(hash: string): Nav | null {
  const h = hash.replace(/^#/, "");
  if (h === "") return null;
  const [path = "", search = ""] = h.split("?", 2);
  const parts = path.split("/").filter((p) => p !== "");
  if (parts[0] === "load") return { screen: "load", tab: "devices", view: {} };
  if (parts[0] !== "results") return null;
  const tab = parts[1] && isTab(parts[1]) ? parts[1] : "devices";
  const view: ViewState = {};
  new URLSearchParams(search).forEach((v, k) => {
    view[k] = v;
  });
  return { screen: "results", tab, view };
}

/** Formats a navigation state as a fragment; empty values are left out. */
export function formatHash(nav: Nav): string {
  if (nav.screen === "load") return "#/load";
  const p = new URLSearchParams();
  for (const k of Object.keys(nav.view).sort()) {
    const v = nav.view[k];
    if (v !== undefined && v !== "") p.set(k, v);
  }
  const s = p.toString().replace(/\+/g, "%20");
  return `#/results/${nav.tab}${s ? "?" + s : ""}`;
}

/** Writes the state: a new history entry (push) or in place. */
export function writeHash(nav: Nav, push: boolean): void {
  const h = formatHash(nav);
  if (window.location.hash === h) return;
  const url = window.location.pathname + window.location.search + h;
  if (push) window.history.pushState(null, "", url);
  else window.history.replaceState(null, "", url);
}

/** Quotes a query value when needed (names with spaces, commas, …). */
export function quote(v: string): string {
  return /^[^\s,()"':|&!<>=~]+$/.test(v) ? v : `"${v.replace(/"/g, '\\"')}"`;
}

/** A sort key and direction written "key:desc". */
export function parseSort<K extends string>(
  s: string | undefined,
  keys: readonly K[],
  dflt: { key: K; desc: boolean },
) {
  if (!s) return dflt;
  const [k = "", d] = s.split(":");
  const key = keys.find((x) => x === k);
  return key ? { key, desc: d === "desc" } : dflt;
}

export function formatSort(s: { key: string; desc: boolean }): string {
  return `${s.key}:${s.desc ? "desc" : "asc"}`;
}
