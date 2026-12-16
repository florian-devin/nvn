import { test as base, expect, type Page } from "@playwright/test";
import { spawn, type ChildProcess } from "node:child_process";
import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

export interface Nvn {
  /** Launch URL with the token, as printed by nvn. */
  url: string;
  /** http://127.0.0.1:<port> */
  origin: string;
  token: string;
  process: ChildProcess;
  /** Resolves with the exit code. */
  exited: Promise<number | null>;
  output: () => string;
}

/**
 * NVN_E2E_CLIENT=window runs the suite with the window mode forced: the
 * launch URL carries client=window as the embedded window's does, so the
 * UI has no upload, download or external drop (REQ-UI-023).
 */
export const inWindow = process.env.NVN_E2E_CLIENT === "window";

const binary = process.env.NVN_BIN ?? resolve(dirname(fileURLToPath(import.meta.url)), "../../bin/nvn");

/** Starts `nvn --no-browser` and waits for its URL. */
export async function startNvn(args: string[] = []): Promise<Nvn> {
  const home = mkdtempSync(join(tmpdir(), "nvn-e2e-"));
  const proc = spawn(binary, ["--no-browser", ...args], {
    env: {
      PATH: process.env.PATH ?? "",
      HOME: home,
      XDG_CONFIG_HOME: join(home, ".config"),
      TMPDIR: home,
      NVN_JOBS: "2",
      LSB_JOBID: "812345",
      LSB_MCPU_HOSTS: "e2e-host 2",
    },
    stdio: ["ignore", "pipe", "pipe"],
  });
  let out = "";
  proc.stdout.on("data", (d: Buffer) => (out += d.toString()));
  proc.stderr.on("data", (d: Buffer) => (out += d.toString()));
  const exited = new Promise<number | null>((done) =>
    proc.on("exit", (code) => {
      rmSync(home, { recursive: true, force: true });
      done(code);
    }),
  );
  const url = await new Promise<string>((ok, fail) => {
    const timer = setTimeout(() => fail(new Error(`nvn did not print its URL:\n${out}`)), 10_000);
    const poll = setInterval(() => {
      const m = /UI\s+(http:\/\/127\.0\.0\.1:\d+\/\?t=[0-9a-f]{64})/.exec(out);
      if (m?.[1]) {
        clearInterval(poll);
        clearTimeout(timer);
        ok(m[1]);
      }
    }, 20);
  });
  const parsed = new URL(url);
  return {
    url: inWindow ? url + "&client=window" : url,
    origin: parsed.origin,
    token: parsed.searchParams.get("t") ?? "",
    process: proc,
    exited,
    output: () => out,
  };
}

/**
 * Test with a fresh nvn process and a page that fails the test on any
 * request leaving 127.0.0.1 (REQ-GEN-008).
 */
export const test = base.extend<{ nvn: Nvn; outside: string[] }>({
  // eslint-disable-next-line no-empty-pattern
  nvn: async ({}, use, testInfo) => {
    const nvn = await startNvn();
    await use(nvn);
    // A failed test carries what nvn printed, and how it ended if it
    // stopped on its own.
    if (testInfo.status !== testInfo.expectedStatus) {
      const ended =
        nvn.process.exitCode !== null || nvn.process.signalCode !== null
          ? `\nnvn exited during the test: code ${nvn.process.exitCode}, signal ${nvn.process.signalCode}\n`
          : "";
      await testInfo.attach("nvn output", { body: nvn.output() + ended, contentType: "text/plain" });
    }
    if (nvn.process.exitCode === null) nvn.process.kill("SIGTERM");
    await nvn.exited;
  },
  outside: async ({ context }, use) => {
    const outside: string[] = [];
    await context.route("**/*", (route) => {
      const host = new URL(route.request().url()).hostname;
      if (host === "127.0.0.1") return route.continue();
      outside.push(route.request().url());
      return route.abort("blockedbyclient");
    });
    await use(outside);
    expect(outside, "requests leaving 127.0.0.1").toEqual([]);
  },
});

/**
 * Saves a file through nvn's file browser in save mode (REQ-UI-023): opens
 * the folder, keeps the default file name, and returns the path written.
 */
export async function saveOnHost(page: Page, folder: string): Promise<string> {
  const dialog = page.getByRole("dialog");
  const field = dialog.getByRole("textbox", { name: "Folder" });
  await field.fill(folder);
  await field.press("Enter");
  await expect(dialog.getByRole("list", { name: folder })).toBeVisible();
  await dialog.getByRole("button", { name: "Save", exact: true }).click();
  const status = page.getByRole("status").filter({ hasText: "Saved to" });
  await expect(status).toBeVisible();
  const path = (await status.locator("code").textContent()) ?? "";
  await page
    .getByRole("dialog", { name: "File saved" })
    .getByRole("button", { name: "Close" })
    .last()
    .click();
  return path;
}

export { expect };
