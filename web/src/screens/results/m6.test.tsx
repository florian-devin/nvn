import { afterEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import type { CapPage, RunSummary, SubcktPage } from "../../api/types.gen";
import { CapacitanceView, capText } from "./CapacitanceView";
import { SourceView } from "./SourceView";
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
      factor: "",
    },
  ],
};

describe("Capacitance tab", () => {
  it("formats capacitances in the view unit", () => {
    expect(capText(18.4e-15, "fF")).toBe("18.40 fF");
    expect(capText(18.4e-15, "pF")).toBe("0.018 pF");
    expect(capText(250e-15, "fF")).toBe("250.0 fF");
  });

  // Covers: REQ-CMP-066
  it("shows multiples of a factor without a unit, on their own bar scale", async () => {
    const symbolic = { ...capPage.rows[0]!, id: 8, c_a: 3, c_b: 5, delta: 2 / 3, factor: "number" };
    vi.spyOn(globalThis, "fetch").mockImplementation(() =>
      respond({ ...capPage, total: 2, rows: [symbolic, capPage.rows[0]] }),
    );
    const { container } = render(
      <CapacitanceView run={run} view={{}} onView={vi.fn()} go={vi.fn()} onError={vi.fn()} />,
    );
    expect(await screen.findByText("3 × number")).toBeTruthy();
    expect(screen.getByText("5 × number")).toBeTruthy();
    expect(screen.getByText("+67 %")).toBeTruthy();
    const widths = [...container.querySelectorAll<HTMLElement>('[aria-hidden="true"] > span[style]')].map(
      (x) => parseFloat(x.style.width),
    );
    expect(widths.map(Math.round)).toEqual([60, 100, 91, 100]);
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
          mapped: false,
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
          mapped: false,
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

describe("Subcircuits tab, per-subcircuit mode", () => {
  it("lists cell pairs and opens their devices", async () => {
    const row = (id: number, a: string, b: string, status: string, differences: number, query: string) => ({
      id,
      path: "",
      depth: 0,
      children: 0,
      cell_a: a,
      cell_b: b,
      status,
      worst: "",
      differences,
      devices_a: 2,
      devices_b: 2,
      instances_a: 1,
      instances_b: 1,
      virtual: false,
      expanded: false,
      query,
      mapped: a !== "" && b !== "" && a !== b,
    });
    const page: SubcktPage = {
      version: 0,
      mode: "per_subckt",
      total: 3,
      offset: 0,
      facets: {},
      with_differences: 1,
      error: null,
      elapsed_us: 1,
      rows: [
        row(0, "nand2", "nand2", "differs", 1, "cell=nand2"),
        row(1, "inv", "inverter", "identical", 0, "(a.cell=inv OR b.cell=inverter)"),
        row(2, "spare", "", "unused", 0, ""),
      ],
    };
    vi.spyOn(globalThis, "fetch").mockImplementation(() => respond(page));
    const go = vi.fn();
    render(<SubcktsView run={run} view={{}} onView={vi.fn()} go={go} onError={vi.fn()} />);
    expect(await screen.findByText("1 difference")).toBeInTheDocument();
    expect(screen.queryByRole("checkbox", { name: "Show all" })).toBeNull();
    expect(screen.getByRole("img", { name: /cell_map/ })).toBeInTheDocument();
    fireEvent.click(screen.getByText("inverter"));
    expect(go).toHaveBeenCalledWith("devices", { q: "(a.cell=inv OR b.cell=inverter) status:identical" });
    fireEvent.click(screen.getByText("spare"));
    expect(go).toHaveBeenCalledTimes(1);
  });
});

// Covers: REQ-UI-010, REQ-GEN-024
describe("Side-by-side source tab", () => {
  it("fetches line ranges only and renders a bounded number of lines", async () => {
    const big = { path: "/x/big.sp", name: "big.sp", dialect: "spice", lines: 1000000, entry: true };
    const r = { ...run, a: { files: [big] }, b: { files: [big] } } as unknown as RunSummary;
    const fetch = vi.spyOn(globalThis, "fetch").mockImplementation((input) => {
      const u = { searchParams: new URLSearchParams(String(input).split("?")[1]) };
      const from = Number(u.searchParams.get("from"));
      const to = Number(u.searchParams.get("to"));
      const lines = Array.from({ length: to - from + 1 }, (_, i) => `R${from + i} a b 1`);
      return respond({ file: big.path, from, lines, total: big.lines });
    });
    const { container } = render(
      <SourceView run={r} view={{}} devices={{}} onView={vi.fn()} go={vi.fn()} onError={vi.fn()} />,
    );
    expect(await screen.findAllByText("R1")).toHaveLength(2);
    for (const [input] of fetch.mock.calls) {
      const u = { searchParams: new URLSearchParams(String(input).split("?")[1]) };
      expect(Number(u.searchParams.get("to")) - Number(u.searchParams.get("from"))).toBeLessThan(2000);
    }
    expect(fetch.mock.calls.length).toBeLessThanOrEqual(4);
    expect(container.querySelectorAll("[style*='top']").length).toBeLessThan(400);
  });
});

// Covers: REQ-CMP-061
describe("Capacitance re-scan", () => {
  it("scans the side when only the largest capacitors are kept", async () => {
    const els = (n: number) =>
      Array.from({ length: n }, (_, i) => ({
        name: `C${i + 1}`,
        value: 1e-15,
        file: "/x/b.dspf",
        line: i + 1,
        location: `b.dspf:${i + 1}`,
        device_id: -1,
      }));
    const base = {
      side: "b",
      nets: ["out", "GND"],
      sum: 2.2e-15,
      count: 6,
      job: "",
      rescan_error: "",
      offset: 0,
    };
    let scanned = false;
    const calls: string[] = [];
    vi.spyOn(globalThis, "fetch").mockImplementation((input, init) => {
      const url = String(input);
      calls.push(`${init?.method ?? "GET"} ${url.split("?")[0]}`);
      if (url.includes("/caps?")) return respond(capPage);
      if (url.includes("/rescan")) return respond({ job: "j9" });
      if (url.includes("/jobs/j9")) {
        scanned = true;
        return respond({
          id: "j9",
          kind: "rescan",
          state: "done",
          stage: "scanning",
          files: 1,
          files_done: 1,
          bytes: 10,
          bytes_done: 10,
          elapsed_ms: 5,
        });
      }
      if (url.includes("/elements"))
        return respond(
          scanned
            ? { ...base, complete: true, rescanned: true, total: 6, elements: els(6) }
            : { ...base, complete: false, rescanned: false, total: 2, elements: els(2) },
        );
      return respond({});
    });
    render(<CapacitanceView run={run} view={{ sel: "7" }} onView={vi.fn()} go={vi.fn()} onError={vi.fn()} />);
    fireEvent.click((await screen.findAllByText(/4 more · show all/))[1]!);
    await waitFor(() => expect(screen.getAllByText("C6").length).toBeGreaterThan(0));
    expect(calls).toContain("POST /api/v1/runs/r1/caps/7/rescan");
  });
});

describe("Side-by-side source tab, navigation", () => {
  const file = { path: "/x/a.sp", name: "a.sp", dialect: "spice", lines: 5000, entry: true };
  const r = { ...run, a: { files: [file] }, b: { files: [file] } } as unknown as RunSummary;
  const lines = (input: string) => {
    const u = new URLSearchParams(input.split("?")[1]);
    const from = Number(u.get("from"));
    const to = Number(u.get("to"));
    return {
      file: file.path,
      from,
      lines: Array.from({ length: to - from + 1 }, () => "R1 a b 1"),
      total: 5000,
    };
  };

  it("sync scroll moves the other pane once, without bouncing", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation((input) => respond(lines(String(input))));
    const { container } = render(
      <SourceView run={r} view={{}} devices={{}} onView={vi.fn()} go={vi.fn()} onError={vi.fn()} />,
    );
    fireEvent.click(screen.getByRole("checkbox", { name: "Sync scroll" }));
    const panes = [...container.querySelectorAll<HTMLDivElement>("[tabindex='0']")].filter((el) =>
      el.className.includes("code"),
    );
    expect(panes).toHaveLength(2);
    const [a, b] = panes as [HTMLDivElement, HTMLDivElement];
    for (const el of [a, b]) {
      let top = 0;
      Object.defineProperty(el, "scrollTop", {
        get: () => top,
        set: (v: number) => (top = v),
        configurable: true,
      });
    }
    a.scrollTop = 180;
    fireEvent.scroll(a);
    expect(b.scrollTop).toBe(180);
    // The browser fires a scroll event on B for that move: A stays put.
    fireEvent.scroll(b);
    expect(a.scrollTop).toBe(180);
    // A scroll of B by the user moves A.
    b.scrollTop = 360;
    fireEvent.scroll(b);
    expect(a.scrollTop).toBe(360);
  });

  it("next difference reaches rows past the first page", async () => {
    const page = (offset: number) => ({
      version: 0,
      total: 1500,
      offset,
      facets: {},
      default_status: true,
      error: null,
      elapsed_us: 1,
      rows: Array.from({ length: Math.min(1000, 1500 - offset) }, (_, i) => ({
        id: offset + i,
        status: "mismatch",
      })),
    });
    const urls: string[] = [];
    vi.spyOn(globalThis, "fetch").mockImplementation((input) => {
      const url = String(input);
      urls.push(url);
      if (url.includes("/devices?")) {
        const u = new URLSearchParams(url.split("?")[1]);
        return respond(page(Number(u.get("offset"))));
      }
      if (url.includes("/devices/"))
        return respond({ row: { a: null, b: null }, origins_a: [], origins_b: [], params: [] });
      return respond(lines(url));
    });
    const onView = vi.fn();
    render(
      <SourceView
        run={r}
        view={{ sel: "999" }}
        devices={{ q: "status:mismatch" }}
        onView={onView}
        go={vi.fn()}
        onError={vi.fn()}
      />,
    );
    fireEvent.click(screen.getByRole("button", { name: "Next difference" }));
    await waitFor(() => expect(onView).toHaveBeenCalledWith({ sel: "1000" }));
    const q = new URLSearchParams(urls.find((u) => u.includes("/devices?"))!.split("?")[1]).get("q");
    expect(q).toBe("(status:mismatch) -status:identical");
  });
});

// Covers: REQ-UI-011
describe("Side-by-side source tab, splitter", () => {
  it("gives side A the remembered share and moves it with the keyboard", async () => {
    localStorage.setItem("nvn.size.source-split", "30");
    const file = { path: "/x/a.sp", name: "a.sp", dialect: "spice", lines: 3, entry: true };
    const r = { ...run, a: { files: [file] }, b: { files: [file] } } as unknown as RunSummary;
    vi.spyOn(globalThis, "fetch").mockImplementation(() =>
      respond({ file: file.path, from: 1, lines: ["R1 a b 1", "R2 a b 1", "R3 a b 1"], total: 3 }),
    );
    const { container } = render(
      <SourceView run={r} view={{}} devices={{}} onView={vi.fn()} go={vi.fn()} onError={vi.fn()} />,
    );
    const split = screen.getByRole("separator");
    const panes = split.parentElement!.parentElement!;
    expect(panes.style.getPropertyValue("--split")).toBe("30%");
    // jsdom has no layout: one percent is 10 px for the keyboard step.
    Object.defineProperty(panes, "clientWidth", { value: 1000 });
    fireEvent.keyDown(split, { key: "ArrowRight", shiftKey: true });
    expect(panes.style.getPropertyValue("--split")).toBe("36.4%");
    expect(localStorage.getItem("nvn.size.source-split")).toBe("36.4");
    fireEvent.doubleClick(split);
    expect(panes.style.getPropertyValue("--split")).toBe("50%");
    expect(container.querySelectorAll("section[aria-label]")).toHaveLength(2);
    localStorage.clear();
  });
});

describe("Side-by-side source tab, used hierarchy", () => {
  const file = {
    path: "/x/lib.sp",
    name: "lib.sp",
    dialect: "spice",
    lines: 5000,
    entry: true,
    unused: [{ from: 10, to: 3000, cell: "spare", cells: 1 }],
  };
  const other = { ...file, path: "/x/b.sp", name: "b.sp", unused: [] };
  const r = { ...run, a: { files: [file] }, b: { files: [other] } } as unknown as RunSummary;
  const mock = () =>
    vi.spyOn(globalThis, "fetch").mockImplementation((input) => {
      const url = String(input);
      if (url.includes("/find")) return respond({ line: 2500, wrapped: false });
      const u = new URLSearchParams(url.split("?")[1]);
      const from = Number(u.get("from"));
      const to = Number(u.get("to"));
      return respond({
        file: file.path,
        from,
        lines: Array.from({ length: to - from + 1 }, () => "R1 a b 1"),
        total: 5000,
      });
    });
  const paneA = (c: HTMLElement) => c.querySelectorAll<HTMLElement>("[tabindex='0']")[0]!;

  it("folds an unused cell, and Go to line inside it opens it and scrolls to the line", async () => {
    mock();
    const { container } = render(
      <SourceView run={r} view={{}} devices={{}} onView={vi.fn()} go={vi.fn()} onError={vi.fn()} />,
    );
    expect(await screen.findByText(/subckt spare: not used from the top cell \(2,991 lines\)/)).toBeTruthy();
    const goTo = screen.getAllByLabelText("Go to line")[0]!;
    fireEvent.change(goTo, { target: { value: "2500" } });
    fireEvent.keyDown(goTo, { key: "Enter" });
    await waitFor(() => expect(paneA(container).scrollTop).toBe(2499 * 18));
    expect(screen.queryByText(/subckt spare/)).toBeNull();
  });

  it("Find scrolls to a match inside a fold, not to the fold", async () => {
    mock();
    const { container } = render(
      <SourceView run={r} view={{}} devices={{}} onView={vi.fn()} go={vi.fn()} onError={vi.fn()} />,
    );
    await screen.findByText(/subckt spare/);
    const find = screen.getAllByLabelText("Find")[0]!;
    fireEvent.change(find, { target: { value: "R1" } });
    fireEvent.keyDown(find, { key: "Enter" });
    await waitFor(() => expect(paneA(container).scrollTop).toBe(2499 * 18));
  });
});
