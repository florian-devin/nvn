import { describe, expect, it } from "vitest";
import { highlightLine, isContinuation } from "./highlight";

const kinds = (line: string, d = "spice") =>
  highlightLine(line, d)
    .filter((s) => s.text.trim() !== "")
    .map((s) => `${s.kind}:${s.text.trim()}`);

describe("highlightLine", () => {
  it("joins back to the line", () => {
    for (const l of ["MN1 d g s b nch w=1u l=0.1u $ note", ".subckt inv a y", "* c", "  + w = 2u"]) {
      expect(
        highlightLine(l, "spice")
          .map((s) => s.text)
          .join(""),
      ).toBe(l);
    }
  });
  it("classifies SPICE tokens", () => {
    expect(kinds("MN1 d g s b nch w=1u $ note")).toEqual([
      "element:MN1",
      "plain:d g s b nch",
      "param:w",
      "plain:=",
      "number:1u",
      "comment:$ note",
    ]);
    expect(kinds(".include 'x.sp'")).toEqual(["keyword:.include", "string:'x.sp'"]);
    expect(kinds("* comment")).toEqual(["comment:* comment"]);
    expect(kinds("*|NET mid 0.4FF")).toEqual(["keyword:*|NET mid 0.4FF"]);
  });
  it("classifies Spectre tokens", () => {
    expect(kinds("subckt inv a y", "spectre")).toEqual(["keyword:subckt", "plain:inv a y"]);
    const c = "/".repeat(2) + " c";
    expect(kinds(c, "spectre")).toEqual([`comment:${c}`]);
  });
  it("finds continuations", () => {
    expect(isContinuation("+ w=1u", "M1 a b c d n", "spice")).toBe(true);
    expect(isContinuation("w=1u", "M1 (a b) n \\", "spectre")).toBe(true);
    expect(isContinuation("M2 a b", "M1 a b", "spice")).toBe(false);
  });
});
