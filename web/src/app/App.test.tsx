import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import type { CompareOptions, Session, Side } from "../api/types.gen";
import { App } from "./App";

const session: Session = {
  version: "1.0.0",
  session_id: "0123456789abcdef",
  resources: {
    workers: 16,
    workers_source: "LSF job 812345: 16 slots on cmp042",
    cpu_summary: "16 workers (LSF job 812345: 16 slots on cmp042)",
    memory_limit: 120 * 2 ** 30,
    memory_source: "cgroup memory.max",
    memory_summary: "limit 120 GiB (cgroup memory.max)",
    notes: [],
  },
  sides: {
    a: side("loading", ["/proj/sram_ctrl_rev12.cir"]),
    b: side("empty", []),
  },
  latest_run: null,
  config_dir: "/home/u/.config/nvn",
  options: options(),
  auto_run: false,
  prelude: "",
  option_origins: { tolerance: "command line" },
  client: "browser",
};

function side(state: Side["state"], paths: string[]): Side {
  return {
    state,
    paths,
    source: "path",
    dialect: "",
    top: "",
    include_paths: [],
    recursive: false,
    generation: 0,
    job: "",
    summary: null,
    error: null,
    prelude: "",
  };
}

function options(): CompareOptions {
  return {
    preset: "Schematic vs post-layout",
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
    min_cap: 1e-17,
    tolerance: 0.005,
    ignore_params: ["ad", "as"],
    ignore_params_for: [],
    exclude: [],
    values: {},
    extra: [],
    sections: [],
    section_map: {},
    model_map: {},
  };
}

class FakeEventSource {
  static readonly CONNECTING = 0;
  static readonly OPEN = 1;
  static readonly CLOSED = 2;
  static last: FakeEventSource | undefined;
  static count = 0;
  readyState = 0;
  onopen: (() => void) | null = null;
  onerror: (() => void) | null = null;
  closed = false;
  constructor(readonly url: string) {
    FakeEventSource.last = this;
    FakeEventSource.count++;
  }
  addEventListener() {}
  close() {
    this.closed = true;
  }
}

describe("App", () => {
  let fetchMock: ReturnType<typeof vi.fn>;

  beforeEach(() => {
    fetchMock = vi.fn(async (url: string, init?: RequestInit) => {
      if (url === "/api/v1/session") return new Response(JSON.stringify(session));
      if (url === "/api/v1/presets")
        return new Response(JSON.stringify([{ name: "Schematic vs post-layout", options: options() }]));
      if (url === "/api/v1/quit" && init?.method === "POST")
        return new Response(JSON.stringify({ stopping: true }));
      return new Response("{}", { status: 404 });
    });
    vi.stubGlobal("fetch", fetchMock);
    vi.stubGlobal("EventSource", FakeEventSource);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("renders the shell with the product name and the given inputs", async () => {
    render(<App />);
    expect(screen.getByText("nvn")).toBeInTheDocument();
    expect(await screen.findByRole("heading", { name: "Compare two SPICE netlists" })).toBeInTheDocument();
    // A is loading (REQ-CLI-002), B waits for a netlist.
    expect(screen.getByText("sram_ctrl_rev12.cir")).toBeInTheDocument();
    expect(screen.getByText("Drop a netlist file or folder")).toBeInTheDocument();
    expect(screen.getByText("Parsing A…")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /Compare netlists/ })).toBeDisabled();
    // REQ-CFG-001: each option says which layer set it.
    expect(
      screen.getByRole("textbox", { name: "Relative tolerance" }).closest("[data-origin]"),
    ).toHaveAttribute("title", "Set by command line");
    expect(FakeEventSource.last?.url).toBe("/api/v1/events");
  });

  it("shows resources in Settings → About (REQ-GEN-036) and quits", async () => {
    render(<App />);
    const settings = await screen.findByRole("button", { name: "Settings" });
    await waitFor(() => expect(settings).toBeEnabled());
    fireEvent.click(settings);
    fireEvent.click(screen.getByRole("button", { name: "About" }));
    expect(screen.getByTestId("about-cpu")).toHaveTextContent(
      "16 workers (LSF job 812345: 16 slots on cmp042)",
    );
    expect(screen.getByTestId("about-memory")).toHaveTextContent("limit 120 GiB (cgroup memory.max)");

    fireEvent.click(screen.getByRole("button", { name: "Quit nvn" }));
    expect(screen.getByRole("alert")).toHaveTextContent("Stop nvn?");
    fireEvent.click(screen.getByRole("button", { name: "Quit nvn" }));
    expect(await screen.findByText("nvn has stopped.")).toBeInTheDocument();
    expect(fetchMock).toHaveBeenCalledWith("/api/v1/quit", expect.objectContaining({ method: "POST" }));
    expect(FakeEventSource.last?.closed).toBe(true);
  });

  it("warns when the connection to nvn is lost", async () => {
    render(<App />);
    await screen.findByRole("heading", { name: "Compare two SPICE netlists" });
    // nvn no longer answers.
    const base = fetchMock.getMockImplementation()!;
    fetchMock.mockImplementation(async (url: string, init?: RequestInit) => {
      if (url === "/api/v1/session") throw new TypeError("Failed to fetch");
      return base(url, init);
    });
    FakeEventSource.last?.onerror?.();
    expect(await screen.findByText("nvn is not running anymore.")).toBeInTheDocument();
  });

  it("warns soon when nvn answers once while it shuts down", async () => {
    render(<App />);
    await screen.findByRole("heading", { name: "Compare two SPICE netlists" });
    const base = fetchMock.getMockImplementation()!;
    let answers = 1;
    fetchMock.mockImplementation(async (url: string, init?: RequestInit) => {
      if (url === "/api/v1/session" && answers-- <= 0) throw new TypeError("Failed to fetch");
      return base(url, init);
    });
    // The stream ended and the browser will retry later on its own; the
    // server still answers the first check, then is gone.
    FakeEventSource.last!.readyState = FakeEventSource.CONNECTING;
    FakeEventSource.last?.onerror?.();
    expect(
      await screen.findByText("nvn is not running anymore.", undefined, { timeout: 3000 }),
    ).toBeInTheDocument();
  });

  it("does not say nvn stopped when only the event stream dropped", async () => {
    render(<App />);
    await screen.findByRole("heading", { name: "Compare two SPICE netlists" });
    const first = FakeEventSource.last!;
    const before = FakeEventSource.count;
    // The browser gave up the stream, but nvn still answers: reconnect.
    first.readyState = FakeEventSource.CLOSED;
    first.onerror?.();
    await waitFor(() => expect(FakeEventSource.count).toBe(before + 1), { timeout: 3000 });
    expect(first.closed).toBe(true);
    expect(screen.queryByText("nvn is not running anymore.")).toBeNull();
  });

  it("saves the options as a user preset, confirming a replacement", async () => {
    const bodies: { overwrite: boolean; description: string }[] = [];
    const base = fetchMock.getMockImplementation()!;
    fetchMock.mockImplementation(async (url: string, init?: RequestInit) => {
      if (url === "/api/v1/presets/My%20PEX" && init?.method === "PUT") {
        const body = JSON.parse(init.body as string) as { overwrite: boolean; description: string };
        bodies.push(body);
        if (!body.overwrite)
          return new Response(JSON.stringify({ error: { code: "CFG-E-PRESET-EXISTS", message: "exists" } }), {
            status: 409,
          });
        const mine = {
          name: "My PEX",
          user: true,
          description: "d",
          options: { ...options(), preset: "My PEX" },
        };
        return new Response(
          JSON.stringify({
            preset: mine,
            path: "/home/u/.config/nvn/presets/my-pex.toml",
            presets: [{ name: "Schematic vs post-layout", user: false, options: options() }, mine],
          }),
        );
      }
      return base(url, init);
    });
    render(<App />);
    fireEvent.click(await screen.findByRole("button", { name: "Save as preset" }));
    const name = screen.getByRole("textbox", { name: "Name" });
    fireEvent.change(name, { target: { value: "schematic VS post-layout" } });
    expect(screen.getByText(/name of a built-in preset/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Save preset" })).toBeDisabled();
    fireEvent.change(name, { target: { value: " My PEX " } });
    fireEvent.change(screen.getByRole("textbox", { name: "Description (optional)" }), {
      target: { value: "d" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Save preset" }));
    expect(
      await screen.findByText("A preset named “My PEX” already exists. Replace it?"),
    ).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Replace" }));
    expect(await screen.findByText(/Preset “My PEX” saved to/)).toBeInTheDocument();
    expect(bodies).toEqual([
      expect.objectContaining({ overwrite: false, description: "d" }),
      expect.objectContaining({ overwrite: true }),
    ]);
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(screen.getByRole("combobox", { name: "Preset" })).toHaveValue("My PEX");
    expect(screen.getByRole("option", { name: "My PEX" })).toBeInTheDocument();
  });

  // Covers: REQ-UI-022
  it("asks before the page closes while a job runs", async () => {
    render(<App />);
    await screen.findByRole("heading", { name: "Compare two SPICE netlists" });
    // Side A is loading.
    const ev = new Event("beforeunload", { cancelable: true });
    window.dispatchEvent(ev);
    expect(ev.defaultPrevented).toBe(true);
  });

  it("lets the page close when no job runs", async () => {
    const idle = { ...session, sides: { a: side("empty", []), b: side("empty", []) } };
    const base = fetchMock.getMockImplementation()!;
    fetchMock.mockImplementation(async (url: string, init?: RequestInit) =>
      url === "/api/v1/session" ? new Response(JSON.stringify(idle)) : base(url, init),
    );
    render(<App />);
    await screen.findByRole("heading", { name: "Compare two SPICE netlists" });
    const ev = new Event("beforeunload", { cancelable: true });
    window.dispatchEvent(ev);
    expect(ev.defaultPrevented).toBe(false);
  });

  // Covers: REQ-UI-023
  it("has no drop zone or upload in the embedded window", async () => {
    const base = fetchMock.getMockImplementation()!;
    fetchMock.mockImplementation(async (url: string, init?: RequestInit) =>
      url === "/api/v1/session"
        ? new Response(JSON.stringify({ ...session, client: "window" }))
        : base(url, init),
    );
    const { container } = render(<App />);
    await screen.findByRole("heading", { name: "Compare two SPICE netlists" });
    expect(screen.queryByText("Drop a netlist file or folder")).toBeNull();
    expect(container.querySelector('input[type="file"]')).toBeNull();
    expect(screen.getAllByRole("button", { name: /Browse/ }).length).toBeGreaterThan(0);
  });
});
