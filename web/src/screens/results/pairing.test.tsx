import { afterEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import type { DeviceDetail, DevicePage, DeviceRow, RunSummary } from "../../api/types.gen";
import { DetailPanel } from "./DetailPanel";
import { PairDialog } from "./PairDialog";

afterEach(() => vi.restoreAllMocks());

const end = (path: string) => ({ path, model: "nch", roles: ["d", "g", "s", "b"], nets: [], merged: 1 });

function row(id: number, status: string, a: string | null, b: string | null, method = ""): DeviceRow {
  return {
    id,
    status,
    underlying_status: status,
    type: "nmos",
    a: a ? end(a) : null,
    b: b ? end(b) : null,
    method,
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
            row(9, "mismatch", "M5", "MB5"),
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
    expect(urls[0]).toContain("q=status:b-only");
    const radios = list.querySelectorAll("input[type=radio]");
    expect([...radios].map((r) => (r as HTMLInputElement).value)).toEqual(["MB2", "MB1", "MB5"]);
    expect(radios[0]).toBeChecked();
    expect(screen.getByText("now paired with M5")).toBeInTheDocument();
    fireEvent.click(radios[1]!);
    fireEvent.click(screen.getByRole("button", { name: "Pair and re-run" }));
    expect(onPair).toHaveBeenCalledWith("MN12", "MB1");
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
    expect(onPair).toHaveBeenCalledWith("MA1", "XB");
  });

  it("offers Unpair on a manual pair, and Pair with… on other rows", async () => {
    const r = row(4, "identical", "MN12", "XB", "manual");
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
    await waitFor(() => expect(onPair).toHaveBeenCalledWith("MN12", "XB", true));
  });
});
