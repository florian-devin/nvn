import { describe, expect, it } from "vitest";
import { hasPair, withoutPair, withPair } from "./deviceMap";

// Covers: REQ-UI-020
describe("device map", () => {
  it("adds a pair and replaces pairs that used either device", () => {
    const m = [
      { a: "M1", b: "X1" },
      { a: "M2", b: "X2" },
      { a: "M3", b: "X3" },
    ];
    expect(withPair(m, "m1", "X2")).toEqual([
      { a: "M3", b: "X3" },
      { a: "m1", b: "X2" },
    ]);
    expect(withPair(undefined, "M1", "X1")).toEqual([{ a: "M1", b: "X1" }]);
  });
  it("removes a pair whatever its case", () => {
    const m = [
      { a: "M1", b: "X1" },
      { a: "M2", b: "X2" },
    ];
    expect(withoutPair(m, "m1", "x1")).toEqual([{ a: "M2", b: "X2" }]);
    expect(hasPair(m, "M2", "x2")).toBe(true);
    expect(hasPair(undefined, "M2", "X2")).toBe(false);
  });
});
