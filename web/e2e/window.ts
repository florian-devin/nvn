import { chromium, type Browser, type Page } from "@playwright/test";
import { spawn, type ChildProcess } from "node:child_process";
import { mkdirSync, mkdtempSync, readFileSync, rmSync } from "node:fs";
import { createServer } from "node:net";
import { tmpdir } from "node:os";
import { join } from "node:path";
import type { Readable } from "node:stream";

/**
 * The end-to-end suite in the real window (REQ-UI-021,
 * specs/quality/testing.md#embedded-window-tests): NVN_E2E_CLIENT=cef runs
 * every page of the suite in the embedded window. NVN_E2E_RUNTIME names a
 * runtime whose helper was built with the window_test tag; the helper is
 * started as nvn starts it (private environment, launch URL on stdin,
 * messages on fd 3), with --remote-debugging-port, and Playwright drives
 * its page over CDP.
 */
export const inCef = process.env.NVN_E2E_CLIENT === "cef";

export interface Window {
  origin: string;
  page: Page;
  /** The helper's stdout and stderr (its error file). */
  log: () => string;
  close: () => Promise<void>;
}

function freePort(): Promise<number> {
  return new Promise((ok, fail) => {
    const s = createServer();
    s.once("error", fail);
    s.listen(0, "127.0.0.1", () => {
      const a = s.address();
      const port = typeof a === "object" && a ? a.port : 0;
      s.close(() => ok(port));
    });
  });
}

/** Waits for the helper's first message on fd 3. */
function firstMessage(
  stream: Readable,
  helper: ChildProcess,
  log: () => string,
): Promise<Record<string, string>> {
  return new Promise((ok, fail) => {
    let buf = "";
    const timer = setTimeout(() => fail(new Error(`the window did not open within 60 s:\n${log()}`)), 60_000);
    stream.on("data", (d: Buffer) => {
      buf += d.toString();
      const i = buf.indexOf("\n");
      if (i >= 0) {
        clearTimeout(timer);
        ok(JSON.parse(buf.slice(0, i)) as Record<string, string>);
      }
    });
    helper.once("exit", (code, signal) => {
      clearTimeout(timer);
      fail(new Error(`the window helper exited (${code ?? signal}) before it was ready:\n${log()}`));
    });
  });
}

/** Opens the window on a launch URL and connects Playwright to it. */
export async function openWindow(launch: string): Promise<Window> {
  const runtime = process.env.NVN_E2E_RUNTIME;
  if (!runtime) throw new Error("NVN_E2E_CLIENT=cef needs NVN_E2E_RUNTIME (a window_test runtime)");
  const priv = mkdtempSync(join(tmpdir(), "nvn-e2e-window-"));
  const env: Record<string, string> = {
    DISPLAY: process.env.DISPLAY ?? ":99",
    LANG: "C.UTF-8",
    GIO_MODULE_DIR: join(runtime, "gio-modules"),
    GSETTINGS_BACKEND: "memory",
    FONTCONFIG_FILE: join(runtime, "fonts", "fonts.conf"),
  };
  for (const [k, d] of [
    ["HOME", "home"],
    ["XDG_CONFIG_HOME", "config"],
    ["XDG_CACHE_HOME", "cache"],
    ["XDG_DATA_HOME", "data"],
    ["TMPDIR", "tmp"],
  ] as const) {
    env[k] = join(priv, d);
    mkdirSync(env[k], { recursive: true, mode: 0o700 });
  }
  const port = await freePort();
  const helper = spawn(join(runtime, "nvn-window"), [priv, `--remote-debugging-port=${port}`], {
    env,
    cwd: priv,
    detached: true, // own process group, as nvn starts it
    stdio: ["pipe", "pipe", "pipe", "pipe"],
  });
  let out = "";
  helper.stdout?.on("data", (d: Buffer) => (out += d.toString()));
  helper.stderr?.on("data", (d: Buffer) => (out += d.toString()));
  const log = () => {
    let cef = "";
    try {
      cef = readFileSync(join(priv, "cef.log"), "utf8");
    } catch {
      // no CEF log yet
    }
    return out + cef;
  };
  const exited = new Promise<void>((done) => helper.once("exit", () => done()));
  helper.stdin?.write(launch + "\n");
  const m = await firstMessage(helper.stdio[3] as Readable, helper, log);
  if (m.event !== "ready") throw new Error(`the window helper reported ${JSON.stringify(m)}:\n${log()}`);

  let browser: Browser | undefined;
  const close = async () => {
    await browser?.close().catch(() => undefined);
    helper.stdin?.end();
    const timeout = new Promise<void>((done) => setTimeout(done, 3000));
    await Promise.race([exited, timeout]);
    try {
      process.kill(-(helper.pid ?? 0), "SIGKILL");
    } catch {
      // the group is gone
    }
    await exited;
    rmSync(priv, { recursive: true, force: true });
  };
  try {
    browser = await chromium.connectOverCDP(`http://127.0.0.1:${port}`);
    const context = browser.contexts()[0];
    const page = context?.pages()[0];
    if (!page) throw new Error("the window has no page");
    await page.setViewportSize({ width: 1440, height: 900 });
    return { origin: new URL(launch).origin, page, log, close };
  } catch (e) {
    await close();
    throw e;
  }
}

/**
 * A page that opens the window on its first navigation, on the launch URL
 * of the nvn instance that serves the target origin, and opens a new
 * window when a test navigates to another nvn (the window never leaves
 * its origin, REQ-CLI-016). onOpen runs on each page as it opens.
 */
let last: Window | undefined;

/** The error file of the window opened last in this worker. */
export function windowLog(): string {
  return last?.log() ?? "";
}

export function windowPage(launches: Map<string, string>): {
  page: Page;
  onOpen: (f: (p: Page) => void) => void;
  current: () => Window | undefined;
  close: () => Promise<void>;
} {
  let cur: Window | undefined;
  const hooks: ((p: Page) => void)[] = [];
  const open = async (origin: string): Promise<Page> => {
    if (cur?.origin === origin) return cur.page;
    await cur?.close();
    cur = undefined;
    const launch = launches.get(origin);
    if (!launch) throw new Error(`no nvn serves ${origin}`);
    cur = await openWindow(launch);
    last = cur;
    for (const h of hooks) h(cur.page);
    return cur.page;
  };
  const page = new Proxy({} as Page, {
    get(_, prop) {
      if (prop === "goto") {
        return async (url: string, options?: Parameters<Page["goto"]>[1]) =>
          (await open(new URL(url).origin)).goto(url, options);
      }
      if (!cur) throw new Error(`page.${String(prop)} before the first page.goto in the window`);
      const v = (cur.page as unknown as Record<string | symbol, unknown>)[prop];
      return typeof v === "function" ? (v as (...a: unknown[]) => unknown).bind(cur.page) : v;
    },
  });
  return {
    page,
    onOpen: (f) => hooks.push(f),
    current: () => cur,
    close: async () => {
      await cur?.close();
      cur = undefined;
    },
  };
}
