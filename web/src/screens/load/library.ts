import { useEffect, useState } from "react";
import { api } from "../../api/client";
import type { CompareOptions, Side, SideSections } from "../../api/types.gen";

export interface Libraries {
  a?: SideSections;
  b?: SideSections;
}

/**
 * Reads the sections of each loaded side (GET /sides/{s}/sections), so
 * that the Load screen can switch to library mode
 * (specs/ui/screens/models.md#load-screen-in-library-mode).
 */
export function useLibraries(sides: { a: Side; b: Side }): Libraries {
  // The sections read, with the side generation they belong to.
  const [read, setRead] = useState<{ a?: [string, SideSections]; b?: [string, SideSections] }>({});
  const keyA = sides.a.state === "loaded" ? `${sides.a.generation}` : "";
  const keyB = sides.b.state === "loaded" ? `${sides.b.generation}` : "";
  useEffect(() => {
    let live = true;
    for (const [letter, key] of [
      ["a", keyA],
      ["b", keyB],
    ] as const) {
      if (!key) continue;
      api.sections(letter).then(
        (s) => live && setRead((cur) => ({ ...cur, [letter]: [key, s] })),
        () => undefined,
      );
    }
    return () => {
      live = false;
    };
  }, [keyA, keyB]);
  return {
    a: keyA && read.a?.[0] === keyA ? read.a[1] : undefined,
    b: keyB && read.b?.[0] === keyB ? read.b[1] : undefined,
  };
}

/** Whether the comparison runs in library mode (REQ-CMP-080). */
export function isLibraryMode(o: CompareOptions, libs: Libraries): boolean {
  if (o.compare_mode === "libraries") return true;
  if (o.compare_mode === "netlists") return false;
  return !!(libs.a?.library && libs.b?.library);
}

/**
 * The B section paired with an A section: through section_map, then
 * by name ("" when B has no such section).
 */
export function pairedSection(a: string, map: Record<string, string> | undefined, b: string[]): string {
  const m = map?.[a];
  if (m !== undefined) return b.includes(m) ? m : "";
  return b.includes(a) ? a : "";
}
