import { test as base, expect, type Page } from "@playwright/test";
import { inCef, windowPage } from "./window";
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
 * NVN_E2E_CLIENT=cef runs it in the embedded window itself (window.ts).
 */
export const inWindow = process.env.NVN_E2E_CLIENT === "window" || inCef;
export { inCef };

/** The launch URL of every nvn started by this worker, by origin. */
const launches = new Map<string, string>();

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
  launches.set(parsed.origin, url + "&client=window");
  return {
    url: inWindow ? url + "&client=window" : url,
    origin: parsed.origin,
    token: parsed.searchParams.get("t") ?? "",
    process: proc,
    exited,
    output: () => out,
  };
}

const withNvn = base.extend<{ nvn: Nvn }>({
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
});

/** Records a request that leaves 127.0.0.1; true if it does. */
function leaves(outside: string[], url: string): boolean {
  const u = new URL(url);
  if (!/^(https?|wss?):$/.test(u.protocol) || u.hostname === "127.0.0.1") return false;
  outside.push(url);
  return true;
}

// The page and the outside check: in the real window, the window's page
// (opened on the first page.goto) and its requests, which no route can
// see before the window loads its launch URL; otherwise Playwright's page
// and a route on its context.
const inBrowser = withNvn.extend<{ outside: string[] }>({
  outside: async ({ context }, use) => {
    const outside: string[] = [];
    await context.route("**/*", (route) =>
      leaves(outside, route.request().url()) ? route.abort("blockedbyclient") : route.continue(),
    );
    await use(outside);
    expect(outside, "requests leaving 127.0.0.1").toEqual([]);
  },
});

const inTheWindow = withNvn.extend<{ outside: string[]; win: ReturnType<typeof windowPage> }>({
  // eslint-disable-next-line no-empty-pattern
  win: async ({}, use, testInfo) => {
    const win = windowPage(launches);
    await use(win);
    const cur = win.current();
    if (cur && testInfo.status !== testInfo.expectedStatus) {
      await testInfo.attach("window log", { body: cur.log(), contentType: "text/plain" });
    }
    await win.close();
  },
  page: async ({ win }, use) => {
    await use(win.page);
  },
  outside: async ({ win }, use) => {
    const outside: string[] = [];
    // Every page of the window's context, its child windows included. The
    // launch URL itself loads before Playwright connects.
    win.onOpen((p) => p.context().on("request", (r) => void leaves(outside, r.url())));
    await use(outside);
    expect(outside, "requests leaving 127.0.0.1").toEqual([]);
  },
});

/**
 * Test with a fresh nvn process and a page that fails the test on any
 * request leaving 127.0.0.1 (REQ-GEN-008).
 */
export const test = (inCef ? inTheWindow : inBrowser) as typeof inBrowser;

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
  // Not the footer's "Preset … saved to …" line, which may still show.
  const status = page.getByRole("status").filter({ hasText: /^Saved to / });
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
