import { describe, expect, it } from "vitest";
import { LineMap } from "./folds";

describe("LineMap", () => {
  // Lines 1-2 shown, 3-5 folded, 6 shown, 7-10 folded, 11-12 shown.
  const m = new LineMap([
    { from: 7, to: 10, cell: "b" },
    { from: 3, to: 5, cell: "a" },
  ]);

  it("maps rows to lines and folds", () => {
    expect(m.rows(12)).toBe(7);
    expect([1, 2, 3, 4, 5, 6].map((r) => m.at(r))).toEqual([
      { line: 1 },
      { line: 2 },
      { fold: { from: 3, to: 5, cell: "a" } },
      { line: 6 },
      { fold: { from: 7, to: 10, cell: "b" } },
      { line: 11 },
    ]);
  });

  it("maps lines to rows, folded lines to their fold", () => {
    expect([1, 2, 3, 4, 5, 6, 7, 10, 11, 12].map((l) => m.row(l))).toEqual([1, 2, 3, 3, 3, 4, 5, 5, 6, 7]);
  });

  it("drops overlapping and empty folds", () => {
    const o = new LineMap([
      { from: 2, to: 4, cell: "a" },
      { from: 3, to: 6, cell: "b" },
      { from: 8, to: 7, cell: "c" },
    ]);
    expect(o.rows(10)).toBe(8);
    expect(o.at(3)).toEqual({ line: 5 });
  });

  it("is the identity without folds", () => {
    const o = new LineMap([]);
    expect(o.rows(5)).toBe(5);
    expect(o.at(4)).toEqual({ line: 4 });
    expect(o.row(4)).toBe(4);
  });
});
