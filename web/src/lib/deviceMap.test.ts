import { describe, expect, it } from "vitest";
import { hasPair, withoutPair, withPair } from "./deviceMap";

// Covers: REQ-UI-020
describe("device map", () => {
  it("adds a pair first and drops the entries it replaces", () => {
    const m = [
      { a: "m1", b: "X1" },
      { a: "M2", b: "X2" },
      { a: "M3", b: "X3" },
    ];
    expect(
      withPair(m, { a: "M1", b: "X2" }, [
        { a: "m1", b: "X1" },
        { a: "M2", b: "X2" },
      ]),
    ).toEqual([
      { a: "M1", b: "X2" },
      { a: "M3", b: "X3" },
    ]);
    expect(withPair(undefined, { a: "M1", b: "X1" })).toEqual([{ a: "M1", b: "X1" }]);
    expect(withPair([{ a: "M1", b: "X1" }], { a: "M1", b: "X1" })).toEqual([{ a: "M1", b: "X1" }]);
  });
  it("removes an entry as written, whatever the row paths", () => {
    const m = [
      { a: "m2", b: "ma" },
      { a: "M2", b: "X2" },
    ];
    expect(withoutPair(m, { a: "m2", b: "ma" })).toEqual([{ a: "M2", b: "X2" }]);
    expect(withoutPair(m, { a: "M2", b: "x2" })).toEqual(m);
    expect(hasPair(m, { a: "M2", b: "X2" })).toBe(true);
    expect(hasPair(m, { a: "m2", b: "MA" })).toBe(false);
    expect(hasPair(undefined, { a: "M2", b: "X2" })).toBe(false);
  });
});
