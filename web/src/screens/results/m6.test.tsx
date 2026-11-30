import { afterEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import type { CapPage, RunSummary, SubcktPage } from "../../api/types.gen";
import { CapacitanceView, capText } from "./CapacitanceView";
import { SubcktsView } from "./SubcktsView";

const run = { id: "r1", version: 0, options: { tolerance: 0.005 } } as unknown as RunSummary;

function respond(body: unknown) {
  return Promise.resolve(new Response(JSON.stringify(body), { status: 200 }));
}

afterEach(() => vi.restoreAllMocks());

const capPage: CapPage = {
  version: 0,
  total: 1,
  offset: 0,
  facets: {},
  error: null,
  elapsed_us: 1,
  summary: {
    pairs: 3,
    outside: 1,
    caps_a: 1,
    caps_b: 4,
    total_a: 2e-15,
    total_b: 2.6e-15,
    tolerance: 0.005,
    abs_tolerance: 1e-17,
  },
  rows: [
    {
      id: 7,
      nets_a: ["out", "GND"],
      nets_b: ["out", "GND"],
      c_a: 2e-15,
      c_b: 2.2e-15,
      count_a: 1,
      count_b: 2,
      delta: 0.1,
      absdelta: 0.2e-15,
      new: false,
      removed: false,
      outside: true,
      unmatched: false,
      ground: true,
    },
  ],
};

describe("Capacitance tab", () => {
  it("formats capacitances in the view unit", () => {
    expect(capText(18.4e-15, "fF")).toBe("18.40 fF");
    expect(capText(18.4e-15, "pF")).toBe("0.018 pF");
    expect(capText(250e-15, "fF")).toBe("250.0 fF");
  });

  it("lists pairs with the view settings and writes them to the view state", async () => {
    const fetch = vi.spyOn(globalThis, "fetch").mockImplementation(() => respond(capPage));
    const onView = vi.fn();
    render(<CapacitanceView run={run} view={{}} onView={onView} go={vi.fn()} onError={vi.fn()} />);
    expect(await screen.findByText("+10 %")).toBeInTheDocument();
    const url = String(fetch.mock.calls[0]?.[0]);
    expect(url).toContain("/runs/r1/caps?");
    expect(url).toContain("ground_merge=true");
    expect(url).toContain("outside_only=true");
    expect(url).toContain("sort=delta%3Adesc");
    expect(screen.getByText("2.00 fF → 2.60 fF")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("checkbox", { name: "Only outside tolerance" }));
    expect(onView).toHaveBeenLastCalledWith({ outside: "0" });
    fireEvent.click(screen.getByRole("button", { name: /Net pair/ }));
    expect(onView).toHaveBeenLastCalledWith({ sort: "pair:asc" });
  });
});

describe("Subcircuits tab", () => {
  it("opens the Devices tab filtered on the selected instance", async () => {
    const page: SubcktPage = {
      version: 0,
      mode: "flatten",
      total: 2,
      offset: 0,
      facets: {},
      with_differences: 1,
      error: null,
      elapsed_us: 1,
      rows: [
        {
          id: 0,
          path: "",
          depth: 0,
          children: 1,
          cell_a: "top",
          cell_b: "top",
          status: "differs",
          worst: "mismatch",
          differences: 1,
          devices_a: 2,
          devices_b: 2,
          instances_a: 1,
          instances_b: 0,
          virtual: false,
          expanded: true,
          query: "",
        },
        {
          id: 1,
          path: "X1",
          depth: 1,
          children: 0,
          cell_a: "inv",
          cell_b: "inv",
          status: "differs",
          worst: "mismatch",
          differences: 1,
          devices_a: 2,
          devices_b: 2,
          instances_a: 0,
          instances_b: 0,
          virtual: false,
          expanded: false,
          query: "path:X1",
        },
      ],
    };
    vi.spyOn(globalThis, "fetch").mockImplementation(() => respond(page));
    const go = vi.fn();
    render(<SubcktsView run={run} view={{}} onView={vi.fn()} go={go} onError={vi.fn()} />);
    fireEvent.click(await screen.findByText("X1"));
    expect(go).toHaveBeenCalledWith("devices", { q: "path:X1" });
    await waitFor(() =>
      expect(screen.getByRole("button", { name: "Collapse (top level)" })).toBeInTheDocument(),
    );
  });
});
