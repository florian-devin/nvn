import { describe, expect, it } from "vitest";
import { bytes, count, eng, parseValue, percent, plural, relativeTime, signedPercent } from "./format";

describe("format", () => {
  it("formats counts, values and percentages", () => {
    expect(count(1284)).toBe("1,284");
    expect(eng(4.2e-7)).toBe("420n");
    expect(eng(1.6e-6)).toBe("1.6u");
    expect(eng(18.4e-15)).toBe("18.4f");
    expect(eng(5e6)).toBe("5meg");
    expect(eng(0)).toBe("0");
    expect(signedPercent(0.0714)).toBe("+7.1 %");
    expect(signedPercent(-0.05)).toBe("−5.0 %");
    expect(percent(0.005)).toBe("0.5 %");
    expect(bytes(412_000)).toBe("412 KB");
    expect(plural(1, "file")).toBe("1 file");
    expect(plural(3, "file")).toBe("3 files");
    expect(relativeTime(new Date(1000).toISOString(), 1000)).toBe("just now");
    expect(relativeTime(new Date(0).toISOString(), 120_000)).toBe("2 min ago");
  });
  it("parses values with SPICE suffixes", () => {
    expect(parseValue("0.5")).toEqual({ value: 0.5, suffixed: false });
    expect(parseValue("2fF")?.value).toBeCloseTo(2e-15);
    expect(parseValue("1meg")?.value).toBe(1e6);
    expect(parseValue("0.5%")).toEqual({ value: 0.5, suffixed: false });
    expect(parseValue("abc")).toBeNull();
  });
});
