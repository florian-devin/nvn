import { defineConfig, devices } from "@playwright/test";

/**
 * End-to-end tests against the real nvn binary (specs/quality/testing.md).
 * CI runs them with Firefox inside a network namespace that only has the
 * loopback interface (scripts/offline-run.sh, REQ-GEN-008).
 * NVN_E2E_BROWSER=chromium runs them in Chromium for local checks.
 */
const browser = process.env.NVN_E2E_BROWSER ?? "firefox";

export default defineConfig({
  testDir: "e2e",
  fullyParallel: true,
  forbidOnly: !!process.env.CI,
  retries: 0,
  reporter: process.env.CI ? [["list"], ["html", { open: "never" }]] : "list",
  use: { trace: "off" },
  projects: [
    browser === "chromium"
      ? { name: "chromium", use: { ...devices["Desktop Chrome"], viewport: { width: 1440, height: 900 } } }
      : { name: "firefox", use: { ...devices["Desktop Firefox"], viewport: { width: 1440, height: 900 } } },
  ],
});
