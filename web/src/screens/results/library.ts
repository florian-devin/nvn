import { strings } from "../../strings";

/** A section pair as shown: "tt", "tt ↔ typical", "ss (A)". */
export function sectionLabel(a: string, b: string): string {
  if (a && b) return a === b ? a : `${a} ↔ ${b}`;
  if (a) return `${a} (A)`;
  if (b) return `${b} (B)`;
  return "";
}

/** The name of a row kind (section, param, model, …). */
export function kindLabel(kind: string): string {
  return strings.library.kinds[kind] ?? kind;
}

/** The status glyph of a matrix cell (specs/ui/screens/models.md#sections-tab). */
export function matrixGlyph(status: string): string {
  switch (status) {
    case "identical":
      return "=";
    case "mismatch":
      return "≠";
    case "a-only":
      return "A";
    case "b-only":
      return "B";
    case "waived":
      return "~";
  }
  return "";
}
