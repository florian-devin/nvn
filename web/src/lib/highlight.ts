/**
 * Dialect-aware syntax highlighting of one netlist line for the source view
 * (specs/ui/screens/source.md): comments, dot commands and keywords,
 * element names, parameter names, numbers and strings.
 */

export type SpanKind = "comment" | "keyword" | "element" | "param" | "number" | "string" | "plain";

export interface Span {
  text: string;
  kind: SpanKind;
}

const spectreKeywords = new Set([
  "subckt",
  "ends",
  "model",
  "parameters",
  "include",
  "simulator",
  "global",
  "ahdl_include",
  "inline",
  "section",
  "endsection",
  "library",
  "endlibrary",
  "statistics",
]);

/** The Spectre line comment (two slashes). */
const slashes = "/".repeat(2);

const numberRe = /^[-+]?(\d+\.?\d*|\.\d+)(e[-+]?\d+)?[a-z]*$/i;

/** Splits a line into highlighted spans; the spans join back to the line. */
export function highlightLine(line: string, dialect: string): Span[] {
  const out: Span[] = [];
  const push = (text: string, kind: SpanKind) => {
    if (text === "") return;
    const last = out[out.length - 1];
    if (last && last.kind === kind) last.text += text;
    else out.push({ text, kind });
  };
  const trimmed = line.trimStart();
  const lead = line.slice(0, line.length - trimmed.length);
  const spectre = dialect === "spectre";
  if (trimmed.startsWith("*|")) {
    push(lead, "plain");
    push(trimmed, "keyword");
    return out;
  }
  if ((!spectre && trimmed.startsWith("*")) || trimmed.startsWith(slashes)) {
    push(line, "comment");
    return out;
  }
  push(lead, "plain");
  let i = lead.length;
  let first = true;
  while (i < line.length) {
    const c = line[i] ?? "";
    if (/\s/.test(c)) {
      let j = i;
      while (j < line.length && /\s/.test(line[j] ?? "")) j++;
      push(line.slice(i, j), "plain");
      i = j;
      continue;
    }
    // Inline comments: "$" (SPICE family) and two slashes (Spectre).
    if ((!spectre && c === "$" && (i === 0 || /\s/.test(line[i - 1] ?? ""))) || line.startsWith(slashes, i)) {
      push(line.slice(i), "comment");
      break;
    }
    if (c === '"' || c === "'") {
      let j = i + 1;
      while (j < line.length && line[j] !== c) j++;
      push(line.slice(i, Math.min(j + 1, line.length)), "string");
      i = j + 1;
      first = false;
      continue;
    }
    if (c === "(" || c === ")" || c === "=" || c === "{" || c === "}" || (c === "+" && first)) {
      push(c, "plain");
      i++;
      if (c === "+") first = false;
      continue;
    }
    let j = i;
    while (j < line.length && !/[\s=()"'{}]/.test(line[j] ?? "")) j++;
    const word = line.slice(i, j);
    let kind: SpanKind = "plain";
    if (line[j] === "=" || (line[j] === " " && line.slice(j).trimStart().startsWith("="))) kind = "param";
    else if (first && word.startsWith(".")) kind = "keyword";
    else if (spectre && spectreKeywords.has(word.toLowerCase())) kind = "keyword";
    else if (first) kind = "element";
    else if (numberRe.test(word)) kind = "number";
    push(word, kind);
    first = false;
    i = j;
  }
  return out;
}

/** Whether a line continues the statement of the line before it. */
export function isContinuation(line: string, previous: string | undefined, dialect: string): boolean {
  if (dialect === "spectre") return previous?.trimEnd().endsWith("\\") ?? false;
  return line.trimStart().startsWith("+");
}
