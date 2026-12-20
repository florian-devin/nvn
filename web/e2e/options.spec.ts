import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { expect, startNvn, test } from "./nvn";

const fixtures = resolve(dirname(fileURLToPath(import.meta.url)), "../../testdata/compare");

// Covers: REQ-UI-024
test("the Options tab lists differing settings and opens their definitions", async ({ page, outside }) => {
  const dir = `${fixtures}/settings-cross-dialect`;
  const nvn = await startNvn([`${dir}/a/top.sp`, `${dir}/b/top.scs`]);
  try {
    await page.goto(nvn.url);
    await expect(page.getByText("Both netlists parsed · ready to compare")).toBeVisible({ timeout: 15_000 });
    await page.keyboard.press("Control+Enter");
    await expect(page.getByRole("tab", { name: /Devices/ })).toHaveAttribute("aria-selected", "true", {
      timeout: 15_000,
    });
    // The preset ignores post and probe: runlvl, errpreset, dvt, extra and vdd differ.
    await expect(page.getByText(/· 5 settings differ/)).toBeVisible();
    const tab = page.getByRole("tab", { name: /Options/ });
    await expect(tab).toContainText("5");
    await page.keyboard.press("5");
    await expect(tab).toHaveAttribute("aria-selected", "true");
    await expect(page.getByText("Simulator options · 2 differ")).toBeVisible();
    await expect(page.getByText("Global parameters · 3 differ")).toBeVisible();
    const rows = page.locator("tbody tr[data-row]");
    // The ignored post and probe rows are listed too, struck through.
    await expect(rows).toHaveCount(7);
    await expect(rows.filter({ hasText: "dvt" })).toContainText("library");

    // Show identical adds the identical rows (ignored rows are always listed).
    await page.getByRole("checkbox", { name: "Show identical" }).check();
    await expect(rows).toHaveCount(12);
    await page.getByRole("checkbox", { name: "Show identical" }).uncheck();

    // The detail panel lists the definitions and opens the source view.
    await rows.filter({ hasText: "vdd" }).click();
    const panel = page.getByRole("complementary", { name: /Parameter vdd/ });
    await expect(panel.getByText("Definitions in A")).toBeVisible();
    await panel.getByRole("button", { name: "top.scs:4" }).click();
    await expect(page.getByRole("tab", { name: /Side-by-side source/ })).toHaveAttribute(
      "aria-selected",
      "true",
    );
    expect(outside).toEqual([]);
  } finally {
    nvn.process.kill("SIGTERM");
    await nvn.exited;
  }
});
