import { describe, expect, it } from "vitest";
import { readdirSync, readFileSync, statSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { strings } from "./strings";

function sources(dir: string): string[] {
  return readdirSync(dir).flatMap((name) => {
    const p = join(dir, name);
    if (statSync(p).isDirectory()) return sources(p);
    return /\.tsx$/.test(name) && !/\.test\.tsx$/.test(name) ? [p] : [];
  });
}

describe("strings (REQ-UI-001)", () => {
  it("names the product nvn", () => {
    expect(strings.product).toBe("nvn");
  });

  it("keeps UI text out of components", () => {
    // JSX text children made of words must come from strings.ts.
    const offenders: string[] = [];
    for (const file of sources(dirname(fileURLToPath(import.meta.url)))) {
      const text = readFileSync(file, "utf8");
      for (const m of text.matchAll(/(?<![=-])>\s*([A-Za-z][A-Za-z ,.'!?]{3,})\s*<\//g)) {
        offenders.push(`${file}: ${m[1]}`);
      }
    }
    expect(offenders).toEqual([]);
  });
});
