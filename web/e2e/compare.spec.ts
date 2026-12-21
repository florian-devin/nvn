import { mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { expect, startNvn, test } from "./nvn";

const fixtures = resolve(dirname(fileURLToPath(import.meta.url)), "../../testdata/compare");

// Covers: REQ-GEN-024, REQ-CLI-002, REQ-CMP-002, REQ-FLT-002, REQ-FLT-003, REQ-UI-002, REQ-UI-003, REQ-UI-004
test("load, compare, filter, reclassify and inspect a device pair", async ({ page, outside }) => {
  const nvn = await startNvn([
    `${fixtures}/param-tolerance/a/top.cir`,
    `${fixtures}/param-tolerance/b/top.cir`,
  ]);
  try {
    await page.goto(nvn.url);
    // The inputs given on the command line are loading or loaded already.
    await expect(page.getByText("Both netlists parsed · ready to compare")).toBeVisible({ timeout: 15_000 });
    const a = page.getByRole("region", { name: "A · Reference" });
    await expect(a.getByText("top.cir")).toBeVisible();
    await expect(a.getByText("SPICE · detected")).toBeVisible();

    // Options: tolerance 1 %.
    const tol = page.getByRole("textbox", { name: "Relative tolerance" });
    await tol.fill("1");
    await tol.press("Enter");
    await page.keyboard.press("Control+Enter");

    await expect(page.getByRole("tab", { name: /Devices/ })).toHaveAttribute("aria-selected", "true", {
      timeout: 15_000,
    });
    await expect(page.getByText(/Topology matches · \d+ differences/)).toBeVisible();
    await expect(page.getByText(/tolerance 1 %/)).toBeVisible();
    const rows = page.locator("tbody tr");
    // The first page of rows arrives after the summary: wait for it before
    // counting (count() does not wait).
    await expect(rows.first()).toBeVisible();
    const before = await rows.count();
    expect(before).toBeGreaterThan(0);
    expect(before).toBeLessThanOrEqual(100); // one page of rows at most

    // Facets and the query box stay in sync both ways.
    await page.getByRole("checkbox", { name: /Identical/ }).check();
    const box = page.getByRole("combobox", { name: "Filter devices" });
    await expect(box).toHaveValue(/^status:/);
    await expect(rows).toHaveCount(4);
    await box.fill("type:nmos");
    await box.press("Enter");
    await expect(rows).toHaveCount(1);
    await expect(page.getByRole("checkbox", { name: /Identical/ })).not.toBeChecked();

    // An invalid query keeps the last valid one and explains the error.
    await box.fill("modle:nch");
    await box.press("Enter");
    await expect(page.getByRole("alert")).toContainText("Did you mean `model`?");
    await expect(rows).toHaveCount(1);
    await box.press("Escape");
    await box.press("Escape");
    await expect(box).toHaveValue("");

    // Detail panel: explanation, source line, parameters.
    await rows.filter({ hasText: "w 420n" }).first().click();
    const panel = page.getByRole("complementary", { name: "Selected pair" });
    await expect(panel.getByText("top.cir:4").first()).toBeVisible();
    await expect(panel.getByRole("table").last()).toContainText("w");
    await page.keyboard.press("Escape");
    await expect(panel).toBeHidden();

    // Reclassification without re-matching: ignoring w removes the w mismatch.
    const count = await rows.count();
    await page.getByRole("button", { name: "w", exact: true }).click();
    await expect(page.getByRole("button", { name: "w", exact: true })).toHaveAttribute(
      "aria-pressed",
      "false",
    );
    await expect.poll(() => rows.count()).toBeLessThan(count);
    // The load screen follows the classification (no stale banner).
    await expect(page.getByText("Options or files changed since this run")).toBeHidden();
    expect(outside).toEqual([]);
  } finally {
    nvn.process.kill("SIGTERM");
    await nvn.exited;
  }
});

// Covers: REQ-IN-001, REQ-IN-002, REQ-INC-008
test("load through the path field and the file browser, swap, open the include tree", async ({
  page,
  nvn,
}) => {
  await page.goto(nvn.url);
  const a = page.getByRole("region", { name: "A · Reference" });
  await a.getByRole("combobox", { name: "Path of netlist A" }).fill(`${fixtures}/conn-difference/a/top.cir`);
  await a.getByRole("button", { name: "Load", exact: true }).click();
  await expect(a.getByText("SPICE · detected")).toBeVisible({ timeout: 10_000 });

  // The file browser lists the fixture folder.
  const b = page.getByRole("region", { name: "B · Candidate" });
  await b.getByRole("button", { name: "Browse…" }).click();
  const dialog = page.getByRole("dialog", { name: "Choose a file or folder for B" });
  await dialog.getByRole("textbox", { name: "Folder" }).fill(`${fixtures}/conn-difference/b`);
  await dialog.getByRole("textbox", { name: "Folder" }).press("Enter");
  await dialog.getByRole("button", { name: /^top\.cir/ }).click();
  await expect(b.getByText("SPICE · detected")).toBeVisible({ timeout: 10_000 });
  await expect(page.getByText("Both netlists parsed · ready to compare")).toBeVisible();

  // Swap keeps both sides loaded.
  await b.getByRole("button", { name: "Swap A and B" }).click();
  await expect(page.getByText("Both netlists parsed · ready to compare")).toBeVisible();
  await a.getByRole("button", { name: /all includes found/ }).click();
  await expect(page.getByRole("dialog", { name: "Includes of A" })).toContainText("entry");
});

// Covers: REQ-UI-025, REQ-UI-026
test("Advanced sets the capacitance tolerance to 0; the Capacitance table fills the screen", async ({
  page,
}) => {
  const dir = mkdtempSync(join(tmpdir(), "nvn-e2e-"));
  const caps = (k: number) =>
    Array.from({ length: 60 }, (_, i) => `C${i} n${i} n${i + 1} ${((1 + i / 10) * k).toFixed(4)}f`).join(
      "\n",
    );
  writeFileSync(join(dir, "a.cir"), `* a\n${caps(1)}\n`);
  writeFileSync(join(dir, "b.cir"), `* b\n${caps(1.004)}\n`);
  const nvn = await startNvn([join(dir, "a.cir"), join(dir, "b.cir")]);
  try {
    await page.goto(nvn.url);
    await expect(page.getByText("Both netlists parsed · ready to compare")).toBeVisible({ timeout: 15_000 });
    await expect(page.getByRole("button", { name: "Ignore instance names" })).toHaveAttribute(
      "aria-pressed",
      "false",
    );
    await page.getByText("Advanced", { exact: true }).click();
    const field = page.getByRole("textbox", { name: "Capacitance tolerance", exact: true });
    await field.fill("0");
    await field.blur();
    // Another preset (2 % on capacitance) keeps it.
    await page.getByRole("combobox", { name: "Preset" }).selectOption("Post-layout vs post-layout");
    await expect(field).toHaveValue("0");
    // Ctrl+Enter applies the line being typed.
    await page.getByRole("textbox", { name: /Other options/ }).fill("cap_abs_tolerance = 0");
    await page.keyboard.press("Control+Enter");
    await page.getByRole("tab", { name: /Capacitance/ }).click({ timeout: 15_000 });
    await expect(page.getByText("Showing 1–60 of 60 pairs outside tolerance")).toBeInViewport();
    // The list starts in the top 40 % of the screen, and its header stays in view.
    const top = (await page.locator("tbody tr").first().boundingBox())!.y;
    expect(top).toBeLessThan(900 * 0.4);
    await expect(page.getByText("Outside ±0 %")).toBeVisible();
    await page.mouse.move(700, 600);
    await page.mouse.wheel(0, 800);
    await expect(page.locator("tbody tr").first()).not.toBeInViewport();
    await expect(page.getByRole("columnheader", { name: "Net pair" })).toBeInViewport();
  } finally {
    nvn.process.kill("SIGTERM");
    await nvn.exited;
  }
});
