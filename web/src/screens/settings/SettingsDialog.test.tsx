import { afterEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { useState } from "react";
import type { Preset, Session, Settings } from "../../api/types.gen";
import { defaultSettings, SettingsContext } from "../../lib/settings";
import { SettingsDialog } from "./SettingsDialog";

afterEach(() => vi.restoreAllMocks());

const settings: Settings = {
  ...defaultSettings,
  editable: true,
  config_file: "/home/u/.config/nvn/config.toml",
  default_preset: "Schematic vs post-layout",
  filters: [{ view: "devices", name: "Extra devices in B", query: "status:b-only", builtin: true }],
};
const preset = (name: string, user: boolean) =>
  ({ name, user, description: "", options: {} }) as unknown as Preset;

function Harness({ onPresets }: { onPresets: (p: Preset[]) => void }) {
  const [s, setS] = useState(settings);
  return (
    <SettingsContext.Provider value={{ settings: s, setSettings: setS }}>
      <span data-testid="page-size">{s.page_size}</span>
      <SettingsDialog
        session={{ resources: { notes: [] } } as unknown as Session}
        presets={[preset("Schematic vs post-layout", false), preset("Mine", true)]}
        run=""
        onPresets={onPresets}
        onClose={() => {}}
        onQuit={async () => {}}
      />
    </SettingsContext.Provider>
  );
}

describe("SettingsDialog", () => {
  it("saves settings, edits filters and presets", async () => {
    const calls: [string, string, unknown][] = [];
    vi.spyOn(globalThis, "fetch").mockImplementation(async (url, init) => {
      const body = init?.body ? JSON.parse(init.body as string) : undefined;
      calls.push([init?.method ?? "GET", String(url), body]);
      if (String(url).includes("/presets/")) return new Response(JSON.stringify([preset("SRAM", true)]));
      if (init?.method === "PUT" && String(url).endsWith("/config"))
        return new Response(JSON.stringify({ ...settings, page_size: 250 }));
      return new Response(JSON.stringify(settings));
    });
    const onPresets = vi.fn();
    render(<Harness onPresets={onPresets} />);
    expect(screen.getByText(/saved at once to \/home\/u\/.config\/nvn\/config.toml/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("radio", { name: "250" }));
    await waitFor(() => expect(screen.getByTestId("page-size")).toHaveTextContent("250"));
    expect(calls[0]).toEqual(["PUT", "/api/v1/config", { page_size: 250 }]);

    fireEvent.click(screen.getByRole("button", { name: "Saved filters" }));
    const name = screen.getByRole("textbox", { name: "Name of Extra devices in B" });
    fireEvent.change(name, { target: { value: "Extra in B" } });
    fireEvent.submit(name);
    await waitFor(() => expect(calls).toHaveLength(2));
    expect(calls[1]).toEqual([
      "PUT",
      "/api/v1/saved-filters/devices/Extra%20in%20B",
      { query: "status:b-only", rename: "Extra devices in B", overwrite: false },
    ]);

    fireEvent.click(screen.getByRole("button", { name: "Presets" }));
    const pname = screen.getByRole("textbox", { name: "Name of Mine" });
    fireEvent.change(pname, { target: { value: "SRAM" } });
    fireEvent.click(screen.getByRole("button", { name: "Rename" }));
    await waitFor(() => expect(onPresets).toHaveBeenCalled());
    expect(calls.find((c) => c[0] === "PATCH")).toEqual(["PATCH", "/api/v1/presets/Mine", { name: "SRAM" }]);
    fireEvent.click(screen.getByRole("button", { name: "Delete" }));
    fireEvent.click(screen.getByRole("button", { name: "Delete?" }));
    await waitFor(() => expect(calls.some((c) => c[0] === "DELETE")).toBe(true));
  });

  it("saves include paths and netlist rules", async () => {
    const calls: [string, unknown][] = [];
    vi.spyOn(globalThis, "fetch").mockImplementation(async (url, init) => {
      calls.push([String(url), init?.body ? JSON.parse(init.body as string) : undefined]);
      return new Response(JSON.stringify(settings));
    });
    render(<Harness onPresets={() => {}} />);
    fireEvent.click(screen.getByRole("button", { name: "Include paths" }));
    fireEvent.change(screen.getByRole("textbox", { name: /Both sides/ }), {
      target: { value: " /pdk/a \n\n/pdk/b" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(calls).toHaveLength(1));
    expect(calls[0]).toEqual([
      "/api/v1/config",
      { include_paths: { common: ["/pdk/a", "/pdk/b"], a: [], b: [] } },
    ]);

    fireEvent.click(screen.getByRole("button", { name: "Netlist rules" }));
    fireEvent.change(screen.getByRole("combobox", { name: "Duplicate subcircuit definitions" }), {
      target: { value: "first" },
    });
    fireEvent.change(screen.getByRole("textbox", { name: /Black-box cells/ }), {
      target: { value: "sram*" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(calls).toHaveLength(2));
    expect(calls[1]![1]).toMatchObject({
      netlist_rules: { duplicate_subckt: "first", blackbox_cells: ["sram*"] },
    });
  });

  it("imports a preset file, confirming a replacement", async () => {
    const bodies: { overwrite: boolean; file_name: string }[] = [];
    vi.spyOn(globalThis, "fetch").mockImplementation(async (url, init) => {
      if (String(url).endsWith("/presets/import")) {
        const b = JSON.parse(init!.body as string) as { overwrite: boolean; file_name: string };
        bodies.push(b);
        if (!b.overwrite)
          return new Response(JSON.stringify({ error: { code: "CFG-E-PRESET-EXISTS", message: "exists" } }), {
            status: 409,
          });
        return new Response(JSON.stringify([preset("Mine", true)]));
      }
      return new Response(JSON.stringify(settings));
    });
    const onPresets = vi.fn();
    render(<Harness onPresets={onPresets} />);
    fireEvent.click(screen.getByRole("button", { name: "Presets" }));
    expect(screen.getByRole("link", { name: "Export" })).toHaveAttribute("href", "/api/v1/presets/Mine");
    const input = screen.getByLabelText(/Import a preset file/);
    // jsdom's File has no text(); Firefox's has.
    const file = { name: "mine.toml", text: async () => "version = 1\n" };
    fireEvent.change(input, { target: { files: [file] } });
    expect(await screen.findByText(/A preset of the same name exists/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Replace" }));
    await waitFor(() => expect(onPresets).toHaveBeenCalled());
    expect(bodies.map((b) => [b.file_name, b.overwrite])).toEqual([
      ["mine.toml", false],
      ["mine.toml", true],
    ]);
  });
});
