import { describe, expect, it } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import type { CompareOptions, Preset, Side } from "../../api/types.gen";
import { OptionsCard, absorbExtra } from "./OptionsCard";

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
  extra: [],
  sections: [],
  section_map: {},
  model_map: {},
} as CompareOptions;

const side = (summary: Record<string, unknown>) => ({ summary }) as unknown as Side;

function card(
  a: Record<string, unknown>,
  b: Record<string, unknown>,
  onChange: (o: CompareOptions) => void = () => {},
  opts: CompareOptions = options,
  presets: Preset[] = [],
) {
  render(
    <OptionsCard
      options={opts}
      initial={opts}
      origins={{}}
      presets={presets}
      sides={{ a: side(a), b: side(b) }}
      onChange={onChange}
    />,
  );
}

describe("OptionsCard", () => {
  // REQ-CMP-022
  it("says that every cell is compared when a side has no top cell", () => {
    card(
      { flat: true, no_top: true, root_cells: ["inv", "nand2"] },
      { flat: true, no_top: false, root_cells: [] },
    );
    expect(screen.getByText(/A has no top cell: every subcircuit is compared/)).toBeTruthy();
    expect(screen.queryByText(/only Flatten both is available/)).toBeNull();
  });

  it("keeps the flat-side reason when every side has a top cell", () => {
    card({ flat: true, no_top: false, root_cells: [] }, { flat: false, no_top: false, root_cells: [] });
    expect(screen.queryByText(/no top cell/)).toBeNull();
  });

  it("turns model matching off with the Match model names switch", () => {
    let got: CompareOptions | undefined;
    card({}, {}, (o) => (got = o));
    const sw = screen.getByRole("button", { name: "Match model names" });
    expect(sw.getAttribute("aria-pressed")).toBe("true");
    fireEvent.click(sw);
    expect(got?.match_model).toBe(false);
  });

  it("shows match_model off and turns it back on", () => {
    let got: CompareOptions | undefined;
    card({}, {}, (o) => (got = o), { ...options, match_model: false });
    const sw = screen.getByRole("button", { name: "Match model names" });
    expect(sw.getAttribute("aria-pressed")).toBe("false");
    fireEvent.click(sw);
    expect(got?.match_model).toBe(true);
  });

  it("takes match_model from the preset that is picked", () => {
    let got: CompareOptions | undefined;
    const presets: Preset[] = [
      { name: "Default", user: false, options: { ...options, preset: "Default" } },
      {
        name: "Renamed models",
        user: true,
        options: { ...options, preset: "Renamed models", match_model: false },
      },
    ];
    card({}, {}, (o) => (got = o), { ...options, preset: "Default" }, presets);
    fireEvent.change(screen.getByRole("combobox"), { target: { value: "Renamed models" } });
    expect(got?.match_model).toBe(false);
    expect(got?.preset).toBe("Renamed models");
  });

  // REQ-UI-020
  it("keeps the manual pairs on a preset change, unless the preset has some", () => {
    const changes: CompareOptions[] = [];
    const mine = [{ a: "MN12", b: "XI3.M0" }];
    const theirs = [{ a: "M1", b: "M2" }];
    const presets: Preset[] = [
      { name: "Default", user: false, options: { ...options, preset: "Default" } },
      { name: "Plain", user: true, options: { ...options, preset: "Plain" } },
      { name: "Pairs", user: true, options: { ...options, preset: "Pairs", device_map: theirs } },
    ];
    card({}, {}, (o) => changes.push(o), { ...options, preset: "Default", device_map: mine }, presets);
    const select = screen.getAllByRole("combobox")[0]!;
    fireEvent.change(select, { target: { value: "Plain" } });
    expect(changes.at(-1)?.device_map).toEqual(mine);
    fireEvent.change(select, { target: { value: "Pairs" } });
    expect(changes.at(-1)?.device_map).toEqual(theirs);
  });

  it("moves an Other options line that has a switch into the switch", () => {
    let got: CompareOptions | undefined;
    card({}, {}, (o) => (got = o));
    fireEvent.click(screen.getByText("Advanced"));
    const box = screen.getByRole("textbox", { name: /Other options/ });
    fireEvent.change(box, { target: { value: "match_model = false\nground_aliases = 0,gnd" } });
    fireEvent.blur(box);
    expect(got?.match_model).toBe(false);
    expect(got?.extra).toEqual(["ground_aliases = 0,gnd"]);
    expect(screen.getByText("Set with its control above: match_model")).toBeTruthy();
  });

  it("adds a hierarchy separator so that XI1.M0 and XI1_M0 pair by name", () => {
    let got: CompareOptions | undefined;
    card({}, {}, (o) => (got = o));
    fireEvent.click(screen.getAllByRole("button", { name: /Add/ })[0]!);
    const input = screen.getByRole("combobox", { name: "Separator" });
    fireEvent.change(input, { target: { value: "_" } });
    fireEvent.keyDown(input, { key: "Enter" });
    expect(got?.path_separators).toEqual([".", "/", "_"]);
  });

  it("removes a hierarchy separator", () => {
    let got: CompareOptions | undefined;
    card({}, {}, (o) => (got = o), { ...options, path_separators: [".", "/", "_"] });
    fireEvent.click(screen.getByRole("button", { name: "Remove /" }));
    expect(got?.path_separators).toEqual([".", "_"]);
  });
});

describe("absorbExtra", () => {
  it("moves a path_separators line into the separators", () => {
    const [o, moved] = absorbExtra(options, ["path_separators = ., /, _", "strip_bang = false"]);
    expect(o.path_separators).toEqual([".", "/", "_"]);
    expect(o.extra).toEqual(["strip_bang = false"]);
    expect(moved).toEqual(["path_separators"]);
  });

  it("keeps lines without a switch or with a value that is not a boolean", () => {
    const [o, moved] = absorbExtra(options, [
      "merge_caps=0",
      "match_model = maybe",
      "tolerance = 1%",
      "# match_model = false",
    ]);
    expect(o.merge_caps).toBe(false);
    expect(o.match_model).toBe(true);
    expect(o.extra).toEqual(["match_model = maybe", "tolerance = 1%", "# match_model = false"]);
    expect(moved).toEqual(["merge_caps"]);
  });

  // REQ-UI-020
  it("lists the manual device pairs and removes them", () => {
    const changes: CompareOptions[] = [];
    const opts = {
      ...options,
      device_map: [
        { a: "MN12", b: "XI3.M0" },
        { a: "MN13", b: "XI3.M1" },
      ],
    };
    card({}, {}, (o) => changes.push(o), opts);
    expect(screen.getByText("Manual device pairs")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Remove MN12 ↔ XI3.M0" }));
    expect(changes.at(-1)?.device_map).toEqual([{ a: "MN13", b: "XI3.M1" }]);
    fireEvent.click(screen.getByRole("button", { name: "Clear" }));
    expect(changes.at(-1)?.device_map).toEqual([]);
  });
});
