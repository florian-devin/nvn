import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import type { CompareOptions, Preset, Side } from "../../api/types.gen";
import { absorbExtra, columnKeys, controls, getOption, groups, setOption } from "../../lib/optionValues";
import { OptionsCard } from "./OptionsCard";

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

  // REQ-UI-025
  it("keeps the Advanced values set by hand on a preset change", () => {
    let got: CompareOptions | undefined;
    const layout = { cap_tolerance: "2%", cap_abs_tolerance: "1e-17", net_map: "", top_contributors: "8" };
    const preset = {
      ...options,
      preset: "Default",
      values: { ...layout, cap_tolerance: "0.5%", top_contributors: "16" },
    };
    const presets: Preset[] = [
      { name: "Default", user: false, options: preset },
      {
        name: "Layout",
        user: false,
        options: { ...options, preset: "Layout", tolerance: 0.01, values: layout },
      },
    ];
    const typed = { ...preset, tolerance: 0, model_map: { nch: "nch_mac" } };
    const [mine] = absorbExtra(typed, ["cap_tolerance = 0", "cap_abs_tolerance = 0", "net_map = VDDA=VDD"]);
    render(
      <OptionsCard
        options={mine}
        initial={preset}
        origins={{}}
        presets={presets}
        sides={{ a: side({}), b: side({}) }}
        onChange={(o) => (got = o)}
      />,
    );
    fireEvent.change(screen.getAllByRole("combobox")[0]!, { target: { value: "Layout" } });
    expect(got?.values).toEqual({
      cap_tolerance: "0%",
      cap_abs_tolerance: "0",
      net_map: "VDDA=VDD",
      // Not set by hand: the preset's.
      top_contributors: "8",
    });
    expect(got?.model_map).toEqual({ nch: "nch_mac" });
    expect(got?.tolerance).toBe(0.01);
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
    fireEvent.change(box, { target: { value: "match_model = false\nground_aliases = 0,gnd\n# later" } });
    fireEvent.blur(box);
    expect(got?.match_model).toBe(false);
    expect(got?.values["ground_aliases"]).toBe("0,gnd");
    expect(got?.extra).toEqual(["# later"]);
    expect(screen.getByText("Moved to its control: match_model, ground_aliases")).toBeTruthy();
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
    expect(o.values["strip_bang"]).toBe("false");
    expect(o.extra).toEqual([]);
    expect(moved).toEqual(["path_separators", "strip_bang"]);
  });

  it("keeps comments, unknown keys and values that are not valid", () => {
    const [o, moved] = absorbExtra(options, [
      "merge_caps=0",
      "match_model = maybe",
      "tolerance = 1%",
      "cap_tolerance = lots",
      "jobs = 4",
      "# match_model = false",
    ]);
    expect(o.merge_caps).toBe(false);
    expect(o.match_model).toBe(true);
    expect(o.extra).toEqual([
      "match_model = maybe",
      "cap_tolerance = lots",
      "jobs = 4",
      "# match_model = false",
    ]);
    expect(o.tolerance).toBe(0.01);
    expect(moved).toEqual(["merge_caps", "tolerance"]);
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

// REQ-UI-025
describe("Advanced controls", () => {
  const values = { ...options, values: { cap_tolerance: "0.5%", cap_abs_tolerance: "1e-17", net_map: "" } };

  it("has a control for every comparison option", () => {
    const schema = JSON.parse(readFileSync("../docs/schema/nvn.result-1.json", "utf8")) as {
      $defs: Record<string, { properties: object }>;
    };
    const keys = Object.keys(schema.$defs["compare.Options"]?.properties ?? {});
    expect(keys.length).toBeGreaterThan(50);
    const missing = keys.filter((k) => !["preset", "all_cells"].includes(k) && !(k in controls));
    expect(missing).toEqual([]);
    const grouped = groups.flatMap((g) => g.keys);
    for (const mode of ["netlists", "libraries"] as const)
      expect(
        Object.keys(controls).filter((k) => ![...grouped, ...columnKeys[mode]].includes(k as never)),
      ).toEqual([]);
  });

  it("reads back what it writes, in a field or in the values", () => {
    for (const [k, v] of [
      ["parasitic_resistors", "keep"],
      ["tolerance", "1%"],
      ["device_map", "MN12=XI3.M0"],
      ["ignore_params_for", "nch*=sa|sb"],
      ["model_map", "a=b"],
      ["shorts", "a=b"],
    ] as const)
      expect(getOption(setOption(options, k, v), k)).toBe(v);
  });

  it("sets the capacitance tolerances to 0", () => {
    const changes: CompareOptions[] = [];
    card({}, {}, (o) => changes.push(o), values);
    for (const [name, want] of [
      ["Capacitance tolerance", { cap_tolerance: "0%" }],
      ["Absolute capacitance tolerance", { cap_abs_tolerance: "0" }],
    ] as const) {
      const box = screen.getByRole("textbox", { name, hidden: true });
      fireEvent.change(box, { target: { value: "0" } });
      fireEvent.blur(box);
      expect(changes.at(-1)?.values).toEqual({ ...values.values, ...want });
    }
    fireEvent.click(screen.getByLabelText("Capacitance tolerance: Same as Relative tolerance"));
    expect(changes.at(-1)?.values["cap_tolerance"]).toBe("same");
  });

  it("applies pairs only when every line is one", () => {
    const changes: CompareOptions[] = [];
    card({}, {}, (o) => changes.push(o), values);
    const box = screen.getByRole("textbox", { name: "Net pairs (A = B)", hidden: true });
    fireEvent.change(box, { target: { value: "VDDA = VDD\nVSSA" } });
    fireEvent.blur(box);
    expect(changes).toEqual([]);
    expect(screen.getByText("Write one per line, such as VDDA = VDD")).toBeTruthy();
    fireEvent.change(box, { target: { value: "VDDA = VDD\nVSSA = VSS" } });
    fireEvent.blur(box);
    expect(changes.at(-1)?.values["net_map"]).toBe("VDDA=VDD,VSSA=VSS");
  });
});
