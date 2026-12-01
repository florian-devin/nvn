import { afterEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { useState } from "react";
import type { Settings } from "../api/types.gen";
import { defaultSettings, SettingsContext } from "../lib/settings";
import { SavedFiltersMenu } from "./SavedFiltersMenu";

afterEach(() => vi.restoreAllMocks());

const settings: Settings = {
  ...defaultSettings,
  editable: true,
  config_file: "/home/u/.config/nvn/config.toml",
  filters: [
    { view: "devices", name: "Size changes > 5 %", query: "status:mismatch delta>5%", builtin: true },
    { view: "nets", name: "Unmatched", query: "method:unmatched", builtin: false },
  ],
};

function Harness({ onApply, query }: { onApply: (q: string) => void; query: string }) {
  const [s, setS] = useState(settings);
  return (
    <SettingsContext.Provider value={{ settings: s, setSettings: setS }}>
      <SavedFiltersMenu tab="devices" query={query} onApply={onApply} />
    </SettingsContext.Provider>
  );
}

describe("SavedFiltersMenu", () => {
  it("applies a filter of the view", () => {
    const onApply = vi.fn();
    render(<Harness onApply={onApply} query="" />);
    fireEvent.click(screen.getByRole("button", { name: "Saved filters" }));
    expect(screen.queryByText("Unmatched")).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: /Save current filter/ })).toBeDisabled();
    fireEvent.click(screen.getByRole("button", { name: /Size changes/ }));
    expect(onApply).toHaveBeenCalledWith("status:mismatch delta>5%");
  });

  it("saves the current query, confirming a replacement", async () => {
    const bodies: unknown[] = [];
    vi.spyOn(globalThis, "fetch").mockImplementation(async (url, init) => {
      const body = JSON.parse(init!.body as string) as { overwrite: boolean };
      bodies.push([String(url), body]);
      if (!body.overwrite)
        return new Response(JSON.stringify({ error: { code: "FLT-E-FILTER-EXISTS", message: "exists" } }), {
          status: 409,
        });
      return new Response(
        JSON.stringify({
          ...settings,
          filters: [
            ...settings.filters,
            { view: "devices", name: "Big W", query: "delta.w>10%", builtin: false },
          ],
        }),
      );
    });
    render(<Harness onApply={() => {}} query="delta.w>10%" />);
    fireEvent.click(screen.getByRole("button", { name: "Saved filters" }));
    fireEvent.click(screen.getByRole("button", { name: /Save current filter/ }));
    fireEvent.change(screen.getByRole("textbox", { name: "Name" }), { target: { value: "Big W" } });
    fireEvent.click(screen.getByRole("button", { name: "Save filter" }));
    expect(await screen.findByText(/already exists. Replace it\?/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Replace" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    expect(bodies[1]).toEqual([
      "/api/v1/saved-filters/devices/Big%20W",
      { query: "delta.w>10%", rename: "", overwrite: true },
    ]);
    fireEvent.click(screen.getByRole("button", { name: "Saved filters" }));
    expect(screen.getByRole("button", { name: /Big W/ })).toBeInTheDocument();
  });
});
