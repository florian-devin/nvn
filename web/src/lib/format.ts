/** Formatting rules of specs/ui/interaction-and-accessibility.md. */

/** Counts with thousands separators: 1,284. */
export function count(n: number): string {
  return n.toLocaleString("en-US");
}

const suffixes: [number, string][] = [
  [1e12, "T"],
  [1e9, "G"],
  [1e6, "meg"],
  [1e3, "k"],
  [1, ""],
  [1e-3, "m"],
  [1e-6, "u"],
  [1e-9, "n"],
  [1e-12, "p"],
  [1e-15, "f"],
  [1e-18, "a"],
];

/** Engineering notation with SPICE suffixes: 4.2e-7 → "420n". */
export function eng(v: number, digits = 4): string {
  if (!Number.isFinite(v)) return String(v);
  if (v === 0) return "0";
  const a = Math.abs(v);
  for (const [f, s] of suffixes) {
    if (a >= f * 0.9999999) {
      const x = v / f;
      return trim(x.toPrecision(digits)) + s;
    }
  }
  return trim(v.toPrecision(digits));
}

function trim(s: string): string {
  if (s.includes("e")) return s;
  return s.includes(".") ? s.replace(/0+$/, "").replace(/\.$/, "") : s;
}

/** A relative value as a signed percentage: 0.0714 → "+7.1 %". */
export function signedPercent(v: number): string {
  const p = v * 100;
  const s = Math.abs(p) >= 10 ? p.toFixed(0) : p.toFixed(1);
  return (p > 0 ? "+" : p < 0 ? "−" : "") + s.replace("-", "") + " %";
}

/** A tolerance: 0.005 → "0.5 %". */
export function percent(v: number): string {
  return trim((v * 100).toPrecision(3)) + " %";
}

/** Bytes: 412 KB, 2.1 MB. */
export function bytes(n: number): string {
  const units = ["B", "KB", "MB", "GB", "TB"];
  let i = 0;
  let x = n;
  while (x >= 1000 && i < units.length - 1) {
    x /= 1000;
    i++;
  }
  return (i === 0 ? String(x) : x >= 100 ? x.toFixed(0) : x.toFixed(1)) + " " + units[i];
}

/** Relative time: "just now", "2 min ago", "3 h ago". */
export function relativeTime(iso: string, now = Date.now()): string {
  const t = Date.parse(iso);
  if (Number.isNaN(t)) return "";
  const s = Math.max(0, Math.round((now - t) / 1000));
  if (s < 45) return "just now";
  const m = Math.round(s / 60);
  if (m < 60) return `${m} min ago`;
  const h = Math.round(m / 60);
  if (h < 24) return `${h} h ago`;
  return `${Math.round(h / 24)} d ago`;
}

/** A duration in milliseconds: "1.8 s", "320 ms", "2 min 5 s". */
export function duration(ms: number): string {
  if (ms < 1000) return `${Math.round(ms)} ms`;
  const s = ms / 1000;
  if (s < 60) return `${s.toFixed(1)} s`;
  return `${Math.floor(s / 60)} min ${Math.round(s % 60)} s`;
}

/** Plural helper: plural(3, "file") → "3 files". */
export function plural(n: number, word: string, many = word + "s"): string {
  return `${count(n)} ${n === 1 ? word : many}`;
}

/**
 * Parses a number with an optional SPICE suffix and unit letters ("2fF",
 * "420n", "1.5"). suffixed is set when a scale suffix was written.
 */
export function parseValue(text: string): { value: number; suffixed: boolean } | null {
  const s = text.trim().toLowerCase().replace(/%$/, "").trim();
  const m = /^([+-]?(?:\d+\.?\d*|\.\d+)(?:e[+-]?\d+)?)(meg|[tgkmunpfa])?[a-z]*$/.exec(s);
  if (!m || m[1] === undefined) return null;
  const factors: Record<string, number> = {
    t: 1e12,
    g: 1e9,
    meg: 1e6,
    k: 1e3,
    m: 1e-3,
    u: 1e-6,
    n: 1e-9,
    p: 1e-12,
    f: 1e-15,
    a: 1e-18,
  };
  const f = m[2] ? (factors[m[2]] ?? 1) : 1;
  return { value: parseFloat(m[1]) * f, suffixed: !!m[2] };
}

/** The CSS-module key of a class name (vite exports camelCase only). */
export function cssKey(name: string): string {
  return name.replace(/-([a-z])/g, (_, c: string) => c.toUpperCase());
}
