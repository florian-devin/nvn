import { existsSync, mkdtempSync, readFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { expect, saveOnHost, test } from "./nvn";

// The UI as the embedded window shows it: the launch URL carries
// client=window. Covers: REQ-UI-023, REQ-API-002
test("in the window, files are chosen and written on the host", async ({ page, nvn, outside }) => {
  await page.goto(nvn.url.includes("client=window") ? nvn.url : nvn.url + "&client=window");
  // The mark is gone from the address bar, like the token.
  expect(page.url()).toBe(nvn.origin + "/");
  const a = page.getByRole("region", { name: "A · Reference" });
  await expect(a.getByRole("button", { name: "Browse…" })).toBeVisible();
  // No drop zone and no file chooser.
  await expect(page.getByText("Drop a netlist file or folder")).toHaveCount(0);
  await expect(page.locator('input[type="file"]')).toHaveCount(0);

  // Save the options as a preset, export it on the host, import it back.
  await page.getByRole("button", { name: "Save as preset" }).click();
  await page.getByRole("textbox", { name: "Name" }).fill("Team PEX");
  await page.getByRole("button", { name: "Save preset" }).click();
  await page.getByRole("button", { name: "Settings" }).click();
  await page.getByRole("button", { name: "Presets" }).click();
  await page.getByRole("button", { name: "Export", exact: true }).click();
  await expect(page.getByRole("dialog", { name: "Save the preset Team PEX" })).toBeVisible();
  const folder = mkdtempSync(join(tmpdir(), "nvn-e2e-preset-"));
  const path = await saveOnHost(page, folder);
  expect(path).toBe(join(folder, "team-pex.toml"));
  expect(readFileSync(path, "utf8")).toContain("Team PEX");

  await page.getByRole("button", { name: "Import a preset file…" }).click();
  const dialog = page.getByRole("dialog", { name: "Import a preset file" });
  await dialog.getByRole("textbox", { name: "Folder" }).fill(folder);
  await dialog.getByRole("textbox", { name: "Folder" }).press("Enter");
  await dialog.getByRole("button", { name: /^team-pex\.toml/ }).click();
  // The preset exists: nvn asks before replacing it.
  await expect(page.getByText(/A preset of the same name exists/)).toBeVisible();
  await page.getByRole("button", { name: "Replace" }).click();
  await expect(page.getByText(/A preset of the same name exists/)).toHaveCount(0);
  expect(existsSync(path)).toBe(true);
  expect(outside).toEqual([]);
});
