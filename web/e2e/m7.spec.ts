import { cpSync, mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { basename, dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { expect, inWindow, saveOnHost, startNvn, test } from "./nvn";

const fixtures = resolve(dirname(fileURLToPath(import.meta.url)), "../../testdata/compare");

/** A copy of a compare fixture, so that a test can change its files. */
function copyFixture(name: string): string {
  const dir = mkdtempSync(join(tmpdir(), "nvn-e2e-fixture-"));
  cpSync(join(fixtures, name), dir, { recursive: true });
  return dir;
}

// Scenario 5 of specs/quality/testing.md. Covers: REQ-CMP-070, REQ-CMP-071
test("Mark as expected writes a waiver, a re-run keeps it, a changed value makes it stale", async ({
  page,
  outside,
}) => {
  const dir = copyFixture("param-tolerance");
  const nvn = await startNvn(["--run", `${dir}/a/top.cir`, `${dir}/b/top.cir`]);
  try {
    await page.goto(nvn.url);
    await expect(page.getByText(/Topology matches · 3 differences/)).toBeVisible({ timeout: 15_000 });
    await page.getByRole("row").filter({ hasText: "M1" }).first().click();
    await page.getByRole("button", { name: "Mark as expected" }).click();
    await page.getByRole("textbox", { name: "Reason (optional)" }).fill("Upsized in layout");
    await page.getByRole("dialog").getByRole("button", { name: "Mark as expected" }).click();
    await expect(page.getByText("Marked as expected (w-0001).")).toBeVisible();
    await expect(page.getByText(/Topology matches · 2 differences/)).toBeVisible();
    await expect(page.getByRole("button", { name: "Waivers: 1 applied" })).toBeVisible();

    // A re-run keeps the waiver applied.
    await page.getByRole("button", { name: "Re-run" }).click();
    await expect(page.getByRole("button", { name: "Waivers: 1 applied" })).toBeVisible({ timeout: 15_000 });

    // The value changes in B: the waiver is stale and M1 differs again.
    const b = join(dir, "b/top.cir");
    writeFileSync(b, readFileSync(b, "utf8").replace("W=0.45U", "W=0.47U"));
    await page.getByRole("button", { name: "Re-run" }).click();
    await expect(page.getByRole("button", { name: "Waivers: 0 applied · 1 stale" })).toBeVisible({
      timeout: 15_000,
    });
    await expect(page.getByText(/Topology matches · 3 differences/)).toBeVisible();
    await page.getByRole("button", { name: "Waivers: 0 applied · 1 stale" }).click();
    await expect(page.getByText("w changed: now 420n → 470n (expected 420n → 450n)")).toBeVisible();
  } finally {
    nvn.process.kill("SIGTERM");
    await nvn.exited;
  }
  expect(outside).toEqual([]);
});

// Scenario 6 of specs/quality/testing.md. Covers: REQ-EXP-001
test("export HTML, CSV and JSON; the HTML report opens offline", async ({ page, browser, outside }) => {
  const nvn = await startNvn([
    "--run",
    `${fixtures}/param-tolerance/a/top.cir`,
    `${fixtures}/param-tolerance/b/top.cir`,
  ]);
  try {
    await page.goto(nvn.url);
    await expect(page.getByText(/Topology matches · \d+ differences/)).toBeVisible({ timeout: 15_000 });
    const download = async (name: RegExp) => {
      await page.getByRole("button", { name: "Export report" }).click();
      const folder = mkdtempSync(join(tmpdir(), "nvn-e2e-export-"));
      if (inWindow) {
        // The window has no downloads: nvn writes the file (REQ-UI-023).
        await page.getByRole("button", { name }).click();
        const path = await saveOnHost(page, folder);
        expect(dirname(path)).toBe(folder);
        return { name: basename(path), path };
      }
      const [d] = await Promise.all([
        page.waitForEvent("download"),
        page.getByRole("link", { name }).click(),
      ]);
      const path = join(folder, d.suggestedFilename());
      await d.saveAs(path);
      return { name: d.suggestedFilename(), path };
    };
    const html = await download(/HTML report/);
    expect(html.name).toMatch(/^nvn-top-vs-top-\d{8}-\d{4}\.html$/);
    const csv = await download(/CSV \(current view\)/);
    expect(csv.name).toMatch(/-devices\.csv$/);
    const lines = readFileSync(csv.path, "utf8").trim().split("\n");
    expect(lines[0]).toMatch(/^status,underlying_status,kind,/);
    expect(lines).toHaveLength(4); // the three differences the view lists
    const json = await download(/JSON \(full result\)/);
    const result = JSON.parse(readFileSync(json.path, "utf8")) as {
      schema: string;
      inputs: { a: { files: { sha256: string }[] } };
    };
    expect(result.schema).toBe("nvn.result/1");
    expect(result.inputs.a.files[0]?.sha256).toMatch(/^[0-9a-f]{64}$/);

    // The report works from the file alone: in a context of its own, it
    // makes no request besides the file itself and its data: URLs.
    const offline = await browser.newContext();
    const report = await offline.newPage();
    const requests: string[] = [];
    report.on("request", (r) => {
      if (r.url() !== `file://${html.path}` && !r.url().startsWith("data:")) requests.push(r.url());
    });
    const errors: string[] = [];
    report.on("pageerror", (e) => errors.push(e.message));
    await report.goto(`file://${html.path}`);
    await expect(report.getByRole("heading", { name: "Devices" })).toBeVisible();
    await expect(report.getByText(/Topology matches · \d+ differences/)).toBeVisible();
    await report.getByRole("searchbox", { name: "Filter Devices" }).fill("M1");
    await expect(report.locator("#t-devices tbody tr:visible")).toHaveCount(1);
    await offline.close();
    expect(requests).toEqual([]);
    expect(errors).toEqual([]);
  } finally {
    nvn.process.kill("SIGTERM");
    await nvn.exited;
  }
  expect(outside).toEqual([]);
});
