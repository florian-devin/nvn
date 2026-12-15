import { mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { expect, startNvn, test } from "./nvn";

const header = ".model nch nmos level=1\n.model nch_svt nmos level=1\n";

/** Two netlists whose M2 / MX differ by model, so matching leaves them one-sided. */
function netlists(): [string, string] {
  const dir = mkdtempSync(join(tmpdir(), "nvn-e2e-pair-"));
  const a = join(dir, "a.cir");
  const b = join(dir, "b.cir");
  writeFileSync(
    a,
    "* a\n" + header + ".subckt top a b c d\nM1 a b c 0 nch w=1u l=1u\nM2 c d a 0 nch w=1u l=1u\n.ends\n",
  );
  writeFileSync(
    b,
    "* b\n" + header + ".subckt top a b c d\nM1 a b c 0 nch w=1u l=1u\nMX c d a 0 nch_svt w=1u l=1u\n.ends\n",
  );
  return [a, b];
}

// Covers: REQ-UI-020, REQ-CMP-044
test("Pair with… pairs two one-sided devices, Unpair restores them", async ({ page, outside }) => {
  const [a, b] = netlists();
  const nvn = await startNvn(["--run", a, b]);
  try {
    await page.goto(nvn.url);
    await expect(page.getByText("Topology differs · 2 differences")).toBeVisible({ timeout: 15_000 });
    await page.getByRole("row").filter({ hasText: "M2" }).first().click();
    await page.getByRole("button", { name: "Pair with…" }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByRole("radio", { name: /MX/ }).check();
    await dialog.getByRole("button", { name: "Pair and re-run" }).click();

    // The new run selects the manual pair.
    await expect(page.getByText(/Paired by hand — 4\/4 terminals, model differs/)).toBeVisible({
      timeout: 15_000,
    });
    await expect(page.getByText(/^Topology matches · 1 differences?$/)).toBeVisible();

    await page.getByRole("button", { name: "Unpair" }).click();
    await expect(page.getByText("Topology differs · 2 differences")).toBeVisible({ timeout: 15_000 });
  } finally {
    nvn.process.kill("SIGTERM");
    await nvn.exited;
  }
  expect(outside).toEqual([]);
});
