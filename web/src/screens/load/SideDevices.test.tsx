import { afterEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { SideDevicesDrawer } from "./SideDevices";

afterEach(() => vi.restoreAllMocks());

describe("SideDevicesDrawer", () => {
  it("lists, sorts and pages the devices of a side", async () => {
    const urls: string[] = [];
    vi.spyOn(globalThis, "fetch").mockImplementation(async (url) => {
      urls.push(String(url));
      return new Response(
        JSON.stringify({
          side: "a",
          generation: 1,
          total: 150,
          offset: 0,
          error: null,
          elapsed_us: 5,
          rows: [
            {
              id: 3,
              path: "XI1.MN0",
              type: "nmos",
              model: "nch",
              pins: [
                { role: "d", net: "out" },
                { role: "g", net: "in" },
              ],
              params: [{ name: "w", value: "420n" }],
              source: "top.cir:12",
            },
          ],
        }),
      );
    });
    render(<SideDevicesDrawer letter="a" generation={1} onClose={() => {}} />);
    expect(await screen.findByText("XI1.MN0")).toBeInTheDocument();
    expect(screen.getByText("d=out g=in")).toBeInTheDocument();
    expect(screen.getByText("w=420n")).toBeInTheDocument();
    expect(screen.getByRole("status")).toHaveTextContent("1–100 of 150 devices");
    expect(urls[0]).toBe("/api/v1/sides/a/devices?q=&sort=instance&offset=0&limit=100");
    fireEvent.click(screen.getByRole("columnheader", { name: /Model/ }));
    await waitFor(() => expect(urls.at(-1)).toContain("sort=model"));
    fireEvent.click(screen.getByRole("columnheader", { name: /Model/ }));
    await waitFor(() => expect(urls.at(-1)).toContain("sort=model%3Adesc"));
    fireEvent.click(screen.getByRole("button", { name: "Next" }));
    await waitFor(() => expect(urls.at(-1)).toContain("offset=100"));
  });
});
