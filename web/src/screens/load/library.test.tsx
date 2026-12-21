import { describe, expect, it } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import type { CompareOptions, Side, SideSections } from "../../api/types.gen";
import { matrixGlyph, sectionLabel } from "../results/library";
import { isLibraryMode, pairedSection } from "./library";
import { OptionsCard, parseMap } from "./OptionsCard";

const options = {
  preset: "",
  ignore_instance_names: true,
  match_model: true,
  path_separators: [".", "/"],
  net_names: "ports",
  hierarchy: "flatten",
  fold_parasitics: true,
  merge_caps: true,
  merge_parallel_mos: true,
  merge_series_r: false,
  merge_series_mos: false,
  min_cap: 0,
  tolerance: 0.005,
  ignore_params: [],
  ignore_params_for: [],
  exclude: [],
  values: {},
  extra: [],
  sections: [],
  section_map: {},
  model_map: {},
} as CompareOptions;

const lib = (...names: string[]) =>
  ({
    library: true,
    reason: "",
    sections: names.map((name) => ({ name, implicit: false, defined: "", params: 1, models: 2 })),
    models: 2,
    params: 1,
    subckts: 0,
    files: 1,
  }) as unknown as SideSections;

const side = { summary: { flat: true, no_top: true, root_cells: [] } } as unknown as Side;

describe("library mode", () => {
  // REQ-CMP-080
  it("follows compare_mode, else the detection of both sides", () => {
    const both = { a: lib("tt"), b: lib("tt") };
    expect(isLibraryMode(options, both)).toBe(true);
    expect(isLibraryMode({ ...options, compare_mode: "netlists" }, both)).toBe(false);
    expect(isLibraryMode(options, { a: lib("tt") })).toBe(false);
    expect(isLibraryMode({ ...options, compare_mode: "libraries" }, {})).toBe(true);
  });

  it("pairs sections by name unless the section map says otherwise", () => {
    expect(pairedSection("tt", {}, ["tt", "ff"])).toBe("tt");
    expect(pairedSection("tt", { tt: "typical" }, ["typical"])).toBe("typical");
    expect(pairedSection("ss", {}, ["tt"])).toBe("");
  });

  it("labels section pairs and matrix cells", () => {
    expect(sectionLabel("tt", "tt")).toBe("tt");
    expect(sectionLabel("tt", "typical")).toBe("tt ↔ typical");
    expect(sectionLabel("ss", "")).toBe("ss (A)");
    expect(matrixGlyph("mismatch")).toBe("≠");
    expect(matrixGlyph("b-only")).toBe("B");
  });

  it("reads model map lines", () => {
    expect(parseMap("nch = nch_svt\n\n bad\npch=pch_svt")).toEqual({ nch: "nch_svt", pch: "pch_svt" });
  });

  // REQ-UI-012
  it("pre-fills the section mapping and edits section_map and sections", () => {
    let last: CompareOptions = options;
    render(
      <OptionsCard
        options={options}
        initial={options}
        origins={{}}
        presets={[]}
        sides={{ a: side, b: side }}
        library={{ a: lib("tt", "ff"), b: lib("typical", "ff") }}
        onChange={(o) => (last = o)}
      />,
    );
    const ff = screen.getByRole<HTMLSelectElement>("combobox", { name: "Section B ff" });
    expect(ff.value).toBe("ff");
    const tt = screen.getByRole<HTMLSelectElement>("combobox", { name: "Section B tt" });
    expect(tt.value).toBe("");
    // "Not in B" only labels a section without a partner: it cannot be chosen.
    expect(Array.from(tt.options).find((o) => o.value === "")?.disabled).toBe(true);
    expect(Array.from(ff.options).some((o) => o.value === "")).toBe(false);
    expect(screen.getByText("Only in B: typical")).toBeTruthy();
    fireEvent.change(tt, { target: { value: "typical" } });
    expect(last.section_map).toEqual({ tt: "typical" });
    fireEvent.click(screen.getByRole("checkbox", { name: "Compare ff" }));
    expect(last.sections).toEqual(["tt"]);
    // The netlist columns are replaced; their options are in the Advanced section.
    expect(screen.queryByText(/Ports and globals anchor the match/)).toBeNull();
    expect(screen.getByText("Net names").closest("details")).toBeTruthy();
  });
});
