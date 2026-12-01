import { describe, expect, it } from "vitest";
import type { CompareOptions, Preset } from "../api/types.gen";
import { optionOrigin } from "./origins";

const base = {
  preset: "Schematic vs post-layout",
  tolerance: 0.005,
  merge_caps: true,
  ignore_params: ["ad", "as"],
} as unknown as CompareOptions;
const presets = [
  { name: "Schematic vs post-layout", user: false, options: base },
  {
    name: "Cross-simulator",
    user: false,
    options: { ...base, preset: "Cross-simulator", tolerance: 0.0001 },
  },
] as unknown as Preset[];
const origins = { tolerance: "options file /d/nvn.toml:4", merge_caps: 'preset "Schematic vs post-layout"' };

// Covers: REQ-CFG-001
describe("optionOrigin", () => {
  it("names the layer of each option", () => {
    expect(optionOrigin("tolerance", base, base, origins, presets)).toBe("Set by options file /d/nvn.toml:4");
    expect(optionOrigin("merge_series_r", base, base, origins, presets)).toBe("Built-in default");
    expect(
      optionOrigin("ignore_params", { ...base, ignore_params: ["as", "ad"] }, base, origins, presets),
    ).toBe("Built-in default");
    expect(optionOrigin("tolerance", { ...base, tolerance: 0.02 }, base, origins, presets)).toBe(
      "Changed in the UI",
    );
    const cross = { ...base, preset: "Cross-simulator", tolerance: 0.0001 };
    expect(optionOrigin("tolerance", cross, base, origins, presets)).toBe("Set by preset “Cross-simulator”");
    expect(optionOrigin("tolerance", { ...cross, tolerance: 0.3 }, base, origins, presets)).toBe(
      "Changed in the UI",
    );
  });
});
