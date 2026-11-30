import { describe, expect, it } from "vitest";
import { formatHash, parseHash, parseSort, quote } from "./nav";

// Covers: REQ-FLT-004
describe("nav", () => {
  it("round-trips a results state", () => {
    const nav = {
      screen: "results" as const,
      tab: "capacitance" as const,
      view: { q: "net:BL* delta>2%", sort: "delta:desc", sel: "4" },
    };
    const h = formatHash(nav);
    expect(h).toBe("#/results/capacitance?q=net%3ABL*%20delta%3E2%25&sel=4&sort=delta%3Adesc");
    expect(parseHash(h)).toEqual(nav);
  });
  it("handles the load screen and unknown fragments", () => {
    expect(parseHash("#/load")?.screen).toBe("load");
    expect(parseHash("")).toBeNull();
    expect(parseHash("#/other")).toBeNull();
    expect(parseHash("#/results/nope")?.tab).toBe("devices");
  });
  it("quotes values", () => {
    expect(quote("BL")).toBe("BL");
    expect(quote("a b")).toBe('"a b"');
    expect(quote('x"y')).toBe('"x\\"y"');
  });
  it("parses sort keys", () => {
    expect(parseSort("ca:desc", ["ca", "cb"] as const, { key: "cb", desc: false })).toEqual({
      key: "ca",
      desc: true,
    });
    expect(parseSort("zz:asc", ["ca"] as const, { key: "ca", desc: true })).toEqual({
      key: "ca",
      desc: true,
    });
  });
});
