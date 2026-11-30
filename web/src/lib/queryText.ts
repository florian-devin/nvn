/**
 * Front-end helpers on query text (specs/filtering/query-language.md): the
 * front end only tokenises, for highlighting and for the two-way sync of
 * facets with the query box (REQ-FLT-002). Parsing, checks and evaluation
 * happen on the server.
 */

export type TokenKind = "field" | "op" | "value" | "keyword" | "paren" | "text" | "space" | "not";

export interface Token {
  kind: TokenKind;
  text: string;
  start: number;
  end: number;
}

const opRe = /^(!=|<=|>=|!~|:|=|<|>|~)/;
const identRe = /^[A-Za-z0-9_.]+/;

function readValue(q: string, i: number): number {
  if (q[i] === '"') {
    let j = i + 1;
    while (j < q.length && q[j] !== '"') j += q[j] === "\\" ? 2 : 1;
    return Math.min(j + 1, q.length);
  }
  if (q[i] === "/") {
    let j = i + 1;
    while (j < q.length && q[j] !== "/") j += q[j] === "\\" ? 2 : 1;
    j = Math.min(j + 1, q.length);
    if (q[j] === "i") j++;
    return j;
  }
  let j = i;
  while (j < q.length && !/\s/.test(q[j] ?? "") && q[j] !== ")" && q[j] !== ",") j++;
  return j;
}

function isKeyword(q: string, i: number, k: string): boolean {
  const s = q.slice(i, i + k.length);
  const next = q[i + k.length];
  return s.toUpperCase() === k && (next === undefined || /[\s()]/.test(next));
}

/** Splits a query into tokens covering the whole text. */
export function tokenize(q: string): Token[] {
  const out: Token[] = [];
  let i = 0;
  const push = (kind: TokenKind, end: number) => {
    out.push({ kind, text: q.slice(i, end), start: i, end });
    i = end;
  };
  while (i < q.length) {
    const c = q[i] ?? "";
    if (/\s/.test(c)) {
      let j = i;
      while (j < q.length && /\s/.test(q[j] ?? "")) j++;
      push("space", j);
      continue;
    }
    if (c === "(" || c === ")") {
      push("paren", i + 1);
      continue;
    }
    if (c === "|" || c === "&") {
      push("keyword", i + 1);
      continue;
    }
    const kw = ["AND", "OR", "NOT"].find((k) => isKeyword(q, i, k));
    if (kw) {
      push("keyword", i + kw.length);
      continue;
    }
    if ((c === "-" || c === "!") && i + 1 < q.length && !/[\s\d]/.test(q[i + 1] ?? "")) {
      push("not", i + 1);
      continue;
    }
    const id = identRe.exec(q.slice(i));
    if (id) {
      const op = opRe.exec(q.slice(i + id[0].length));
      if (op) {
        push("field", i + id[0].length);
        push("op", i + op[0].length);
        // Values separated by commas.
        while (i < q.length) {
          const end = readValue(q, i);
          if (end === i) break;
          push("value", end);
          if (q[i] === ",") push("op", i + 1);
          else break;
        }
        continue;
      }
    }
    push("text", Math.max(readValue(q, i), i + 1));
  }
  return out;
}

/** A top-level term: its text range and, for a predicate, field and values. */
interface Term {
  start: number;
  end: number;
  negated: boolean;
  field?: string;
  op?: string;
  values?: string[];
}

function terms(q: string): { terms: Term[]; hasOr: boolean } {
  const toks = tokenize(q);
  const out: Term[] = [];
  let depth = 0;
  let hasOr = false;
  let cur: Term | null = null;
  for (const t of toks) {
    if (t.kind === "space") {
      if (depth === 0 && cur) {
        out.push(cur);
        cur = null;
      }
      continue;
    }
    if (depth === 0 && t.kind === "keyword") {
      if (cur) out.push(cur);
      cur = null;
      if (/^(or|\|)$/i.test(t.text)) hasOr = true;
      continue;
    }
    if (!cur) cur = { start: t.start, end: t.end, negated: false };
    cur.end = t.end;
    if (t.kind === "paren") depth += t.text === "(" ? 1 : -1;
    if (depth !== 0 || t.kind === "paren") {
      cur.field = undefined;
      cur.values = undefined;
      cur.op = "group";
      continue;
    }
    if (cur.op === "group") continue;
    if (t.kind === "not" && cur.start === t.start) cur.negated = true;
    else if (t.kind === "field") cur.field = t.text.toLowerCase();
    else if (t.kind === "op" && !cur.op) cur.op = t.text;
    else if (t.kind === "value") (cur.values ??= []).push(unquote(t.text));
  }
  if (cur) out.push(cur);
  return { terms: out, hasOr };
}

function unquote(v: string): string {
  return v.startsWith('"') && v.endsWith('"') && v.length >= 2 ? v.slice(1, -1).replace(/\\"/g, '"') : v;
}

function quote(v: string): string {
  return /[\s,()"]/.test(v) ? `"${v.replace(/"/g, '\\"')}"` : v;
}

/**
 * The values of the top-level "field:v1,v2" clause, or null when the query
 * has none (or only a negated one).
 */
export function clauseValues(q: string, fields: string[]): string[] | null {
  const { terms: ts, hasOr } = terms(q);
  if (hasOr) return null;
  for (const t of ts) {
    if (t.field && fields.includes(t.field) && !t.negated && t.op === ":" && t.values) return t.values;
  }
  return null;
}

/**
 * Rewrites the top-level clause on a field: replaced by field:values, or
 * removed when values is null. Other clauses on the field (negated or with
 * another operator) are removed too, so that the facet owns its field.
 */
export function setClause(q: string, fields: string[], name: string, values: string[] | null): string {
  const { terms: ts, hasOr } = terms(q);
  let base: string;
  if (hasOr) {
    base = q.trim() ? `(${q.trim()})` : "";
  } else {
    const keep = ts.filter((t) => !(t.field && fields.includes(t.field)));
    base = keep.map((t) => q.slice(t.start, t.end)).join(" ");
  }
  const clause = values && values.length > 0 ? `${name}:${values.map(quote).join(",")}` : "";
  return [clause, base].filter((s) => s.trim() !== "").join(" ");
}

/** Converts a UTF-16 offset (JavaScript) to the server's offsets (same). */
export const cursorOffset = (n: number) => n;
