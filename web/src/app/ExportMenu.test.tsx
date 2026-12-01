import { afterEach, describe, expect, it } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import { ExportMenu } from "./ExportMenu";

afterEach(() => {
  window.location.hash = "";
});

describe("ExportMenu", () => {
  it("exports the current Devices query", () => {
    window.location.hash = "#/results/devices?q=" + encodeURIComponent("type:nmos delta>5%");
    render(<ExportMenu run="r2" />);
    const button = screen.getByRole("button", { name: "Export report" });
    expect(button).toHaveAttribute("aria-expanded", "false");
    fireEvent.click(button);
    const links = screen.getAllByRole("link");
    expect(links.map((l) => l.getAttribute("href"))).toEqual([
      "/api/v1/runs/r2/export?format=html&q=type%3Anmos+delta%3E5%25",
      "/api/v1/runs/r2/export?format=csv&view=devices&q=type%3Anmos+delta%3E5%25",
      "/api/v1/runs/r2/export?format=json",
    ]);
    fireEvent.keyDown(links[0]!, { key: "Escape" });
    expect(screen.queryByRole("link")).not.toBeInTheDocument();
  });

  it("exports the table of the current tab", () => {
    window.location.hash = "#/results/subckts?q=status%3Adiffers";
    render(<ExportMenu run="r2" />);
    fireEvent.click(screen.getByRole("button", { name: "Export report" }));
    expect(screen.getByRole("link", { name: /CSV \(current view\)/ })).toHaveAttribute(
      "href",
      "/api/v1/runs/r2/export?format=csv&view=subcircuits",
    );
    expect(screen.getByRole("link", { name: /HTML report/ })).toHaveAttribute(
      "href",
      "/api/v1/runs/r2/export?format=html",
    );
  });
});
