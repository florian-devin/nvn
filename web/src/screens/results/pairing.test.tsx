import { afterEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import type { DeviceDetail, DevicePage, DeviceRow, RunSummary } from "../../api/types.gen";
import { DetailPanel } from "./DetailPanel";
import { PairDialog } from "./PairDialog";

afterEach(() => vi.restoreAllMocks());

const end = (path: string) => ({ path, model: "nch", roles: ["d", "g", "s", "b"], nets: [], merged: 1 });

function row(
  id: number,
  status: string,
  a: string | null,
  b: string | null,
  method = "",
  extra: Partial<DeviceRow> = {},
): DeviceRow {
  return {
    id,
    status,
    underlying_status: status,
    type: "nmos",
    a: a ? end(a) : null,
    b: b ? end(b) : null,
    method,
    ...extra,
  } as unknown as DeviceRow;
}

function detail(r: DeviceRow, closest = ""): DeviceDetail {
  return {
    row: r,
    closest,
    closest_id: -1,
    explanation: r.method === "manual" ? "Paired by hand — 4/4 terminals, same model. Names differ." : "",
    score: 0,
    terminals: [],
    params: [],
    origins_a: [],
    origins_b: [],
    waived_by: [],
  } as unknown as DeviceDetail;
}

function page(rows: DeviceRow[]): DevicePage {
  return { total: rows.length, rows, facets: {} } as unknown as DevicePage;
}

// Covers: REQ-UI-020
describe("Pair with…", () => {
  it("lists the one-sided devices of the other side, closest first, and pairs", async () => {
    const urls: string[] = [];
    vi.spyOn(globalThis, "fetch").mockImplementation(async (url) => {
      urls.push(decodeURIComponent(String(url)));
      return new Response(
        JSON.stringify(
          page([
            row(7, "b-only", null, "MB1"),
            row(8, "b-only", null, "MB2"),
            row(9, "mismatch", "M5", "MB5", "manual", { device_map: { a: "m5", b: "mb5" } }),
            row(10, "b-only", null, "R1", "", { type: "res" }),
          ]),
        ),
      );
    });
    const onPair = vi.fn();
    render(
      <PairDialog
        run="r1"
        detail={detail(row(3, "a-only", "MN12", null), "MB2")}
        onClose={() => {}}
        onPair={onPair}
      />,
    );
    const list = await screen.findByRole("list", { name: "Candidate devices" });
    expect(urls[0]).toContain("q=status:b-only type:nmos");
    const radios = list.querySelectorAll("input[type=radio]");
    expect([...radios].map((r) => (r as HTMLInputElement).value)).toEqual(["MB2", "MB1", "MB5"]);
    expect(radios[0]).toBeChecked();
    expect(screen.getByText("now paired with M5")).toBeInTheDocument();
    fireEvent.click(radios[1]!);
    fireEvent.click(screen.getByRole("button", { name: "Pair and re-run" }));
    expect(onPair).toHaveBeenLastCalledWith({ a: "MN12", b: "MB1" }, []);
    // Taking the device of a manual pair drops that pair's entry as written.
    fireEvent.click(radios[2]!);
    fireEvent.click(screen.getByRole("button", { name: "Pair and re-run" }));
    expect(onPair).toHaveBeenLastCalledWith({ a: "MN12", b: "MB5" }, [{ a: "m5", b: "mb5" }]);
  });

  it("picks a device of A for a B-only row", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation(
      async () => new Response(JSON.stringify(page([row(2, "a-only", "MA1", null)]))),
    );
    const onPair = vi.fn();
    render(
      <PairDialog
        run="r1"
        detail={detail(row(3, "b-only", null, "XB"))}
        onClose={() => {}}
        onPair={onPair}
      />,
    );
    expect(screen.getByRole("button", { name: "Pair and re-run" })).toBeDisabled();
    fireEvent.click(await screen.findByRole("radio"));
    fireEvent.click(screen.getByRole("button", { name: "Pair and re-run" }));
    expect(onPair).toHaveBeenCalledWith({ a: "MA1", b: "XB" }, []);
  });

  it("offers Unpair on a manual pair, and Pair with… on other rows", async () => {
    // The entry was written with an element merged into the device.
    const r = row(4, "identical", "MN12", "XB", "manual", { device_map: { a: "mn13", b: "XB" } });
    vi.spyOn(globalThis, "fetch").mockImplementation(async () => new Response(JSON.stringify(detail(r))));
    const onPair = vi.fn();
    const run = { id: "r1", version: 1, options: { ignore_params_for: [] } } as unknown as RunSummary;
    render(
      <DetailPanel
        run={run}
        id={4}
        onClose={() => {}}
        onSelect={() => {}}
        onReclassify={() => {}}
        onSource={() => {}}
        onNet={() => {}}
        onPair={onPair}
      />,
    );
    expect(await screen.findByText(/Paired by hand/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Pair with…" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Unpair" }));
    await waitFor(() => expect(onPair).toHaveBeenCalledWith(null, [{ a: "mn13", b: "XB" }]));
  });

  it("does not pair a preselected candidate that the query no longer lists", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation(async (url) => {
      const rows = String(url).includes("MB1") ? [] : [row(7, "b-only", null, "MB2")];
      return new Response(JSON.stringify(page(rows)));
    });
    render(
      <PairDialog
        run="r1"
        detail={detail(row(3, "a-only", "MN12", null), "MB2")}
        onClose={() => {}}
        onPair={vi.fn()}
      />,
    );
    expect(await screen.findByRole("radio", { name: /MB2/ })).toBeChecked();
    expect(screen.getByRole("button", { name: "Pair and re-run" })).toBeEnabled();
    const box = screen.getByRole("combobox", { name: "Devices query" });
    fireEvent.change(box, { target: { value: "MB1" } });
    fireEvent.keyDown(box, { key: "Enter" });
    expect(await screen.findByText("No device matches this query.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Pair and re-run" })).toBeDisabled();
  });
});
