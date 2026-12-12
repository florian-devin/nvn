import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { expect, startNvn, test } from "./nvn";

const fixtures = resolve(dirname(fileURLToPath(import.meta.url)), "../../testdata/compare");

// End-to-end scenario 9 (specs/quality/testing.md): two model libraries.
// Covers: REQ-UI-012, REQ-CMP-080, REQ-CMP-083, REQ-CMP-086
test("compare two model libraries: Models, Sections and Mark as expected", async ({ page, outside }) => {
  const nvn = await startNvn([
    `${fixtures}/lib-corner-param/a/models.lib`,
    `${fixtures}/lib-corner-param/b/models.lib`,
  ]);
  try {
    await page.goto(nvn.url);
    // The load screen switches to library mode.
    await expect(page.getByRole("heading", { name: "Compare two model libraries" })).toBeVisible({
      timeout: 15_000,
    });
    await expect(page.getByText("Both libraries read · ready to compare")).toBeVisible();
    const a = page.getByRole("region", { name: "A · Reference" });
    await expect(a.getByText("sections", { exact: true })).toBeVisible();
    await expect(a.getByRole("table", { name: "Sections" })).toContainText("ff");

    // The section mapping is pre-filled by name.
    await expect(page.getByRole("combobox", { name: "Section B tt" })).toHaveValue("tt");
    await expect(page.getByRole("combobox", { name: "Section B ff" })).toHaveValue("ff");
    await expect(page.getByRole("checkbox", { name: "Compare ff" })).toBeChecked();

    await page.getByRole("button", { name: /Compare libraries/ }).click();

    // Models tab, grouped by item.
    await expect(page.getByRole("tab", { name: /Models/ })).toHaveAttribute("aria-selected", "true", {
      timeout: 15_000,
    });
    await expect(page.getByRole("tab", { name: /Devices/ })).toHaveCount(0);
    await expect(page.getByText(/Libraries differ · \d+ differences/)).toBeVisible();
    const table = page.getByRole("region", { name: "Models" });
    const rows = table.locator("tbody tr");
    await expect(rows.filter({ hasText: "dvth_n" })).toHaveCount(1);
    // A bin shows its family and range; it differs in ff only.
    const label = "nch L [20n, 1u) × W [100n, 10u)";
    const bin = rows.filter({ hasText: label });
    await expect(bin).toHaveCount(1);
    await expect(bin).toContainText("ff (1 of 2)");
    // The chevron lists one child row per section where the item differs.
    await table.getByRole("button", { name: `Show the sections of ${label}` }).click();
    await expect(rows.filter({ hasText: label })).toHaveCount(2);
    // Item × section lists the per-section rows.
    await page.getByRole("button", { name: "Item × section" }).click();
    await expect(rows.filter({ hasText: label })).toHaveCount(1);
    await page.getByRole("button", { name: "Item", exact: true }).click();

    // Sections tab: a matrix cell opens the detail panel.
    await page.getByRole("tab", { name: /Sections/ }).click();
    await expect(page.getByRole("table", { name: "Items by section" })).toBeVisible();
    await expect(page.getByText("Section parameters changed")).toBeVisible();
    const cell = page.locator(`[data-cell="${label}|ff"]`);
    await expect(cell).toHaveText("≠");
    await cell.click();
    const panel = page.getByRole("complementary", { name: "Selected item" });
    await expect(panel).toBeVisible();
    await expect(panel.locator('tr[data-param="vth0"]')).toContainText("dvth_n");

    // Mark as expected on a card parameter.
    await panel.getByRole("button", { name: "Mark vth0 as expected" }).click();
    const dialog = page.getByRole("dialog", { name: "Mark as expected" });
    await dialog.getByRole("textbox").fill("corner retuned");
    await dialog.getByRole("button", { name: "Mark as expected" }).click();
    await expect(dialog).toBeHidden();
    await expect(panel.getByText("Waived", { exact: true })).toBeVisible();
    await expect(page.getByText(/1 applied/)).toBeVisible();
    expect(outside).toEqual([]);
  } finally {
    nvn.process.kill("SIGTERM");
    await nvn.exited;
  }
});
