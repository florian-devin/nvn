import { afterEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import type { RunSummary, SettingDetail, SettingRow, SettingsPage } from "../../api/types.gen";
import { SettingsView } from "./SettingsView";

const run = { id: "r1", version: 0 } as unknown as RunSummary;

function respond(body: unknown) {
  return Promise.resolve(new Response(JSON.stringify(body), { status: 200 }));
}

afterEach(() => vi.restoreAllMocks());

const src = (file: string, line: number) => ({ path: "", file, line, location: `${file}:${line}`, text: "" });

function settingRow(over: Partial<SettingRow>): SettingRow {
  return {
    id: 0,
    kind: "option",
    name_a: "reltol",
    name_b: "reltol",
    value_a: { raw: "1e-3", num: 0.001 },
    value_b: { raw: "1e-4", num: 0.0001 },
    flag_a: false,
    flag_b: false,
    delta: -0.9,
    status: "mismatch",
    underlying_status: "mismatch",
    waived: false,
    waived_by: [],
    ignored: false,
    ignored_by: "",
    source_a: src("top.sp", 2),
    source_b: src("top.scs", 3),
    overridden_a: 0,
    overridden_b: 0,
    dialect_a: "hspice",
    dialect_b: "spectre",
    statement_a: "",
    statement_b: "opts",
    library: false,
    ...over,
  };
}

const page = (over: Partial<SettingsPage> = {}): SettingsPage => ({
  version: 0,
  compared: true,
  reason: "",
  rows: 3,
  differences: 2,
  options: 1,
  params: 1,
  total: 3,
  offset: 0,
  error: null,
  items: [
    settingRow({}),
    settingRow({
      id: 1,
      name_a: "runlvl",
      name_b: "errpreset",
      value_a: { raw: "5", num: 5 },
      value_b: { raw: "moderate", num: null },
      delta: null,
      status: "waived",
      waived: true,
    }),
    settingRow({
      id: 2,
      kind: "param",
      name_a: "dvt",
      name_b: "dvt",
      value_a: { raw: "0", num: 0 },
      value_b: { raw: "0.01", num: 0.01 },
      library: true,
      overridden_a: 2,
    }),
  ],
  ...over,
});

const detail: SettingDetail = {
  row: settingRow({}),
  defs_a: [
    {
      value: { raw: "1e-2", num: 0.01 },
      flag: false,
      source: src("/w/inc.sp", 9),
      statement: "",
      dialect: "hspice",
      subckt: "",
      library: false,
      section: "",
      effective: false,
    },
    {
      value: { raw: "1e-3", num: 0.001 },
      flag: false,
      source: src("/w/top.sp", 2),
      statement: "",
      dialect: "hspice",
      subckt: "",
      library: false,
      section: "",
      effective: true,
    },
  ],
  defs_b: [],
};

// Covers: REQ-UI-024
describe("Options tab", () => {
  it("lists the settings in two groups with mapped names and library marks", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation(() => respond(page()));
    render(<SettingsView run={run} view={{}} onView={vi.fn()} go={vi.fn()} onError={vi.fn()} />);
    expect(await screen.findByText("Simulator options · 1 differ")).toBeInTheDocument();
    expect(screen.getByText("Global parameters · 1 differ")).toBeInTheDocument();
    expect(screen.getByText("runlvl → errpreset")).toBeInTheDocument();
    expect(screen.getByText("library")).toBeInTheDocument();
    expect(screen.getByText("+2")).toBeInTheDocument();
    expect(screen.getAllByText("≠ Value").length).toBe(2);
  });

  it("says why settings are not compared", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation(() =>
      respond(page({ compared: false, reason: "compare_settings = false", items: [], rows: 0, total: 0 })),
    );
    render(<SettingsView run={run} view={{}} onView={vi.fn()} go={vi.fn()} onError={vi.fn()} />);
    expect(
      await screen.findByText("Settings are not compared: compare_settings = false."),
    ).toBeInTheDocument();
  });

  it("opens the definitions of a row and links them to the source view", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation((input) =>
      respond(String(input).includes("/settings/0") ? detail : page()),
    );
    const go = vi.fn();
    render(<SettingsView run={run} view={{ sel: "0" }} onView={vi.fn()} go={go} onError={vi.fn()} />);
    fireEvent.click(await screen.findByText("/w/inc.sp:9"));
    expect(go).toHaveBeenCalledWith("source", { fa: "/w/inc.sp", la: "9" });
    expect(screen.getByText("effective")).toBeInTheDocument();
    expect(screen.getByText("Not defined on this side.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Mark as expected" })).toBeInTheDocument();
  });
});
