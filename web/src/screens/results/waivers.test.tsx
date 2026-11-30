import { afterEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import type { DeviceDetail, Waiver, WaiverList } from "../../api/types.gen";
import { MarkExpectedDialog, WaiversDrawer, waiverText } from "./Waivers";

afterEach(() => vi.restoreAllMocks());

const w1: Waiver = {
  id: "w-0001",
  target: { kind: "device", a: ["MN12"], b: ["XI3.M0"] },
  query: "",
  param: "w",
  expect: { a: "420n", b: "450n" },
  reason: "upsized",
  created: "2026-11-30",
  line: 3,
  status: "applied",
  message: "",
  rows: 1,
};
const w2: Waiver = {
  ...w1,
  id: "w-0002",
  target: null,
  query: "model:rm1",
  param: "",
  expect: null,
  status: "stale",
  message: "device A MX9 not found",
  rows: 0,
};

function list(ws: Waiver[], extra: Partial<WaiverList> = {}): WaiverList {
  return {
    file: "/home/u/.local/nvn/waivers/a-vs-b.toml",
    default: true,
    exists: true,
    error: "",
    warnings: [],
    run: "r1",
    waivers: ws,
    counts: {},
    ...extra,
  };
}

describe("waivers", () => {
  it("describes targets", () => {
    expect(waiverText(w1)).toBe("device A MN12 ↔ B XI3.M0 · w: 420n → 450n");
    expect(waiverText(w2)).toBe("model:rm1");
  });

  it("lists, edits and deletes waivers (REQ-CMP-071)", async () => {
    const calls: [string, string, unknown][] = [];
    vi.spyOn(globalThis, "fetch").mockImplementation(async (url, init) => {
      const body = init?.body ? JSON.parse(init.body as string) : undefined;
      calls.push([init?.method ?? "GET", String(url), body]);
      if (init?.method === "PATCH")
        return new Response(JSON.stringify(list([{ ...w1, reason: "checked" }, w2])));
      if (init?.method === "DELETE") return new Response(JSON.stringify(list([w1])));
      if (init?.method === "PUT")
        return new Response(JSON.stringify(list([], { file: "/x/w.toml", default: false })));
      return new Response(JSON.stringify(list([w1, w2])));
    });
    render(<WaiversDrawer run="r1" onClose={() => {}} />);
    expect(await screen.findByTestId("waiver-file")).toHaveTextContent("a-vs-b.toml");
    expect(screen.getByText("Applied")).toBeInTheDocument();
    expect(screen.getByText("Stale")).toBeInTheDocument();
    expect(screen.getByText("device A MX9 not found")).toBeInTheDocument();

    const reason = screen.getByRole("textbox", { name: "Reason w-0001" });
    fireEvent.change(reason, { target: { value: "checked" } });
    fireEvent.submit(reason);
    await waitFor(() =>
      expect(screen.getByRole("textbox", { name: "Reason w-0001" })).toHaveValue("checked"),
    );
    expect(calls).toContainEqual(["PATCH", "/api/v1/waivers/w-0001", { reason: "checked" }]);

    const item = screen.getByRole("listitem", { name: "w-0002" });
    fireEvent.click(item.querySelector("button:last-of-type")!);
    expect(screen.getByRole("alert")).toHaveTextContent("Delete waiver w-0002?");
    fireEvent.click(screen.getAllByRole("button", { name: "Delete" })[1]!);
    await waitFor(() => expect(screen.queryByText("model:rm1")).not.toBeInTheDocument());
    expect(calls.at(-1)?.slice(0, 2)).toEqual(["DELETE", "/api/v1/waivers/w-0002"]);

    fireEvent.change(screen.getByRole("textbox", { name: /Absolute path/ }), {
      target: { value: "/x/w.toml" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Use" }));
    expect(await screen.findByText("/x/w.toml")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Use the default file" })).toBeInTheDocument();
  });

  it("marks a parameter mismatch as expected", async () => {
    const fetchMock = vi
      .spyOn(globalThis, "fetch")
      .mockImplementation(async () => new Response(JSON.stringify(list([w1]))));
    const onDone = vi.fn();
    const detail = { row: { id: 4, status: "mismatch", changed: ["w"] } } as unknown as DeviceDetail;
    render(<MarkExpectedDialog run="r1" detail={detail} params={["w"]} onClose={() => {}} onDone={onDone} />);
    expect(
      screen.getByText(/each differing parameter \(w\), locked to the current values/),
    ).toBeInTheDocument();
    fireEvent.change(screen.getByRole("textbox", { name: "Reason (optional)" }), {
      target: { value: " upsized " },
    });
    fireEvent.click(screen.getByRole("button", { name: "Mark as expected" }));
    await waitFor(() => expect(onDone).toHaveBeenCalled());
    expect(fetchMock).toHaveBeenCalledWith(
      "/api/v1/waivers",
      expect.objectContaining({
        method: "POST",
        body: JSON.stringify({ run: "r1", row: 4, reason: "upsized" }),
      }),
    );
  });
});
