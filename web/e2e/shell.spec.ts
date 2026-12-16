import { expect, inCef, test } from "./nvn";

const csp =
  "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; font-src 'self'; " +
  "img-src 'self' data: blob:; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'";

// Covers: REQ-CLI-001, REQ-GEN-003, REQ-GEN-004, REQ-GEN-008, REQ-GEN-011
test("the launch URL opens the shell, moves the token to a cookie and loads only local assets", async ({
  page,
  nvn,
  outside,
}) => {
  const response = await page.goto(nvn.url);
  expect(response?.headers()["content-security-policy"]).toBe(csp);
  // The token is gone from the address bar.
  expect(page.url()).toBe(nvn.origin + "/");
  // In the window mode a second cookie marks the window (REQ-UI-023).
  const cookies = (await page.context().cookies()).filter((c) => c.name.startsWith("nvn_session_"));
  expect(cookies).toHaveLength(1);
  expect(cookies[0]).toMatchObject({ value: nvn.token, httpOnly: true, sameSite: "Strict", path: "/" });

  await expect(page.getByRole("heading", { name: "Compare two SPICE netlists" })).toBeVisible();
  await expect(page.getByText("nvn", { exact: true })).toBeVisible();

  // The bundled fonts are used.
  const fonts = await page.evaluate(async () => {
    await document.fonts.ready;
    return [...document.fonts].filter((f) => f.status === "loaded").map((f) => f.family.replace(/"/g, ""));
  });
  expect(fonts).toContain("Inter");
  expect(fonts).toContain("JetBrains Mono");
  expect(outside).toEqual([]);
});

// Covers: REQ-GEN-012
test("pages and the API refuse requests without the token", async ({ page, nvn, request }) => {
  if (inCef) {
    // The window always opens on the launch URL: forget its cookie.
    await page.goto(nvn.url);
    await page.context().clearCookies();
  }
  // Firefox under Playwright sometimes never reports the navigation to a
  // 401 page as committed, even with waitUntil "commit" (seen on #34 and
  // #37): navigate from the page and wait for the response and the text.
  const [res] = await Promise.all([
    page.waitForResponse((r) => r.url() === nvn.origin + "/"),
    page.evaluate((u) => {
      location.href = u;
    }, nvn.origin + "/"),
  ]);
  expect(res.status()).toBe(401);
  await expect(page.getByText("session link printed by nvn")).toBeVisible();

  const api = await request.get(nvn.origin + "/api/v1/session");
  expect(api.status()).toBe(401);
  expect((await api.json()).error.code).toBe("API-E-UNAUTHORIZED");

  const wrong = await request.get(nvn.origin + "/?t=" + "0".repeat(64), { maxRedirects: 0 });
  expect(wrong.status()).toBe(401);
});

// Covers: REQ-GEN-013
test("a foreign Host header is refused", async ({ nvn, request }) => {
  const res = await request.get(nvn.origin + "/api/v1/session", {
    headers: { Host: "attacker.example", Authorization: `Bearer ${nvn.token}` },
  });
  expect(res.status()).toBe(403);
});

// Covers: REQ-GEN-036, REQ-CLI-005
test("Settings → About shows the resources, and Quit stops nvn", async ({ page, nvn, outside }) => {
  await page.goto(nvn.url);
  await page.getByRole("button", { name: "Settings" }).click();
  const dialog = page.getByRole("dialog", { name: "Settings" });
  await dialog.getByRole("button", { name: "About" }).click();
  await expect(dialog.getByTestId("about-cpu")).toHaveText("2 workers (NVN_JOBS=2)");
  await expect(dialog.getByTestId("about-memory")).toContainText("limit");

  await dialog.getByRole("button", { name: "Quit nvn" }).click();
  await dialog.getByRole("button", { name: "Quit nvn" }).click();
  await expect(page.getByText("nvn has stopped.")).toBeVisible();
  expect(await nvn.exited).toBe(0);
  expect(nvn.output()).toContain("Quit requested from the user interface.");
  expect(outside).toEqual([]);
});

test("the UI warns when nvn stops", async ({ page, nvn }) => {
  await page.goto(nvn.url);
  await expect(page.getByRole("heading", { name: "Compare two SPICE netlists" })).toBeVisible();
  nvn.process.kill("SIGINT");
  expect(await nvn.exited).toBe(130);
  await expect(page.getByText("nvn is not running anymore.")).toBeVisible();
});

test("the third-party notices are served", async ({ page, nvn }) => {
  await page.goto(nvn.url);
  const res = await page.request.get(nvn.origin + "/THIRD_PARTY_NOTICES.md");
  expect(res.status()).toBe(200);
  const text = await res.text();
  expect(text).toContain("## react ");
  expect(text).toContain("## Inter (font)");
});
