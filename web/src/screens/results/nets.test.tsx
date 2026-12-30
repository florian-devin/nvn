import { afterEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import type { NetPage, NetRow, RunSummary } from "../../api/types.gen";
import { NetsView } from "./NetsView";

const run = {
  id: "r1",
  version: 0,
  options: { tolerance: 0.01 },
  interchangeable: { groups: 1, devices: 4, nets: 2 },
} as unknown as RunSummary;

function respond(body: unknown) {
  return Promise.resolve(new Response(JSON.stringify(body), { status: 200 }));
}

afterEach(() => vi.restoreAllMocks());

function netRow(over: Partial<NetRow>): NetRow {
  return {
    id: 0,
    a: "mid",
    b: "mid",
    method: "topology",
    port: false,
    global: false,
    ground: false,
    pins_a: 4,
    pins_b: 4,
    aliases_a: 0,
    aliases_b: 0,
    ctotal_a: 0,
    ctotal_b: 0,
    delta: 0,
    rtotal_a: 0,
    rtotal_b: 0,
    rcount_a: 0,
    rcount_b: 0,
    rdelta: 0,
    rnew: false,
    routside: false,
    rwaived: false,
    rwaived_by: [],
    group: 0,
    ...over,
  };
}

const page = (compared: boolean): NetPage => ({
  version: 0,
  total: 2,
  offset: 0,
  facets: {},
  error: null,
  elapsed_us: 1,
  summary: {
    nets_a: 2,
    nets_b: 2,
    paired: 2,
    anchored: 1,
    auto: 1,
    unpaired_a: 0,
    unpaired_b: 0,
    resistance: {
      compared,
      reason: compared ? "" : "side A has no parasitic resistors",
      nets: 2,
      outside: compared ? 1 : 0,
      tolerance: 0.01,
      abs_tolerance: 1,
      total_a: compared ? 6.6 : 0,
      total_b: 7.82,
    },
  },
  rows: [
    netRow({
      id: 0,
      rtotal_a: 4.6,
      rtotal_b: 5.8,
      rcount_a: 4,
      rcount_b: 4,
      rdelta: 0.26,
      routside: compared,
    }),
    netRow({
      id: 1,
      a: "out",
      b: "out",
      method: "anchor-port",
      group: 3,
      rtotal_a: 2,
      rtotal_b: 2.02,
      rcount_a: 2,
      rcount_b: 2,
    }),
  ],
});

// Covers: REQ-CMP-065
describe("Net mapping tab: total resistance", () => {
  it("shows the resistance column and card, and filters nets outside tolerance", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation(() => respond(page(true)));
    const onView = vi.fn();
    render(<NetsView run={run} view={{}} onView={onView} go={vi.fn()} onError={vi.fn()} />);
    expect(await screen.findByText("4.6 Ω → 5.8 Ω")).toBeInTheDocument();
    expect(screen.getByText("2 Ω → 2.02 Ω")).toBeInTheDocument();
    expect(screen.getByText("+26 %")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: /Total R outside ±1 %/ }));
    expect(onView).toHaveBeenLastCalledWith({ q: "routside:true" });
  });

  // Covers: REQ-CMP-058
  it("marks and lists the interchangeable nets", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation(() => respond(page(true)));
    const onView = vi.fn();
    render(<NetsView run={run} view={{}} onView={onView} go={vi.fn()} onError={vi.fn()} />);
    expect(await screen.findByText("interchangeable")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: /Interchangeable/ }));
    expect(onView).toHaveBeenLastCalledWith({ q: "group>0" });
  });

  it("says why the resistance is not compared", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation(() => respond(page(false)));
    render(<NetsView run={run} view={{}} onView={vi.fn()} go={vi.fn()} onError={vi.fn()} />);
    expect(await screen.findByText("Total R: not compared")).toBeInTheDocument();
    expect(screen.getByText("side A has no parasitic resistors")).toBeInTheDocument();
    expect(screen.queryByText("+26 %")).not.toBeInTheDocument();
  });
});
