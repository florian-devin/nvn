import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import type { Session } from "../api/types.gen";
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
    a: { state: "pending", paths: ["/proj/sram_ctrl_rev12.cir"] },
    b: { state: "empty", paths: [] },
  },
  latest_run: null,
  config_dir: "/home/u/.config/nvn",
};

class FakeEventSource {
  static last: FakeEventSource | undefined;
  onopen: (() => void) | null = null;
  onerror: (() => void) | null = null;
  closed = false;
  constructor(readonly url: string) {
    FakeEventSource.last = this;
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
    expect(screen.getByText("/proj/sram_ctrl_rev12.cir")).toBeInTheDocument();
    expect(screen.getByText("No netlist given.")).toBeInTheDocument();
    expect(FakeEventSource.last?.url).toBe("/api/v1/events");
  });

  it("shows resources in Settings → About (REQ-GEN-036) and quits", async () => {
    render(<App />);
    const settings = await screen.findByRole("button", { name: "Settings" });
    await waitFor(() => expect(settings).toBeEnabled());
    fireEvent.click(settings);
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
    FakeEventSource.last?.onerror?.();
    expect(await screen.findByText("nvn is not running anymore.")).toBeInTheDocument();
  });
});
