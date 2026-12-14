import { expect, test } from "../smoke";
import { snapCurrent, snapOverlay } from "../snap";

// A chunk that fails to download, at boot or on a later navigation, must end
// in a clear error with a retry, never in a loader that spins for good.
const CHUNK_FAILURE =
  /Failed to (load resource|fetch dynamically imported module)|ERR_INTERNET_DISCONNECTED|404/;

test("a chunk that fails at boot shows an error and Retry recovers", async ({
  page,
  issues,
}) => {
  issues.allow(CHUNK_FAILURE);
  let blocked = 0;
  await page.route(/\/assets\/HomeView-[^/]+\.js$/, (route) => {
    blocked += 1;
    return route.abort("internetdisconnected");
  });
  await page.goto("/");
  const error = page.locator('[data-test="chunk-load-error"]');
  await expect(error).toBeVisible({ timeout: 30_000 });
  await expect(
    error.getByRole("heading", { name: "ShellCN could not finish loading" }),
  ).toBeVisible();
  // One automatic reload, then the error instead of a loop.
  expect(blocked).toBe(2);
  await snapOverlay(page, "chunk-error-boot");

  await page.unroute(/\/assets\/HomeView-[^/]+\.js$/);
  await error.getByRole("button", { name: "Retry" }).click();
  await expect(
    page.getByRole("heading", { name: /^Welcome back/ }),
  ).toBeVisible({
    timeout: 30_000,
  });
  await expect(error).toBeHidden();
});

test("a chunk a deploy removed reloads once onto the page asked for", async ({
  page,
  issues,
}) => {
  issues.allow(CHUNK_FAILURE);
  await page.goto("/");
  await expect(
    page.getByRole("heading", { name: /^Welcome back/ }),
  ).toBeVisible();
  let served404 = 0;
  await page.route(/\/assets\/RecordingsView-[^/]+\.js$/, (route) => {
    served404 += 1;
    return served404 === 1
      ? route.fulfill({ status: 404, body: "gone" })
      : route.continue();
  });
  await page.getByRole("link", { name: /^recordings$/i }).click();
  await expect(page).toHaveURL(/\/recordings$/, { timeout: 30_000 });
  await expect(
    page.getByRole("heading", { name: "My Recordings" }),
  ).toBeVisible({ timeout: 30_000 });
  await expect(page.locator('[data-test="chunk-load-error"]')).toHaveCount(0);
  expect(served404).toBe(2);
});

test("an entry chunk that fails to load leaves the splash for an error and Retry recovers", async ({
  page,
  issues,
}) => {
  issues.allow(CHUNK_FAILURE);
  const entry = /\/assets\/index-[^/]+\.js$/;
  let blocked = 0;
  await page.route(entry, (route) => {
    blocked += 1;
    return route.abort("internetdisconnected");
  });
  await page.goto("/");
  const splash = page.locator("#boot-splash");
  const alert = splash.getByRole("alert");
  await expect(
    alert.getByRole("heading", { name: "ShellCN could not finish loading" }),
  ).toBeVisible({ timeout: 30_000 });
  // One automatic reload, then the error instead of a loop.
  expect(blocked).toBe(2);
  const retry = alert.getByRole("button", { name: "Retry" });
  await expect(retry).toBeFocused();
  await expect(splash.getByRole("status")).toBeHidden();
  await snapCurrent(page, "boot-entry-error");
  await page.evaluate(() => document.documentElement.classList.add("dark"));
  await snapCurrent(page, "boot-entry-error");

  await page.unroute(entry);
  await retry.click();
  await expect(
    page.getByRole("heading", { name: /^Welcome back/ }),
  ).toBeVisible({ timeout: 30_000 });
  await expect(splash).toHaveCount(0);
});

test("a slow entry chunk says it is still loading, then the app comes up", async ({
  page,
}) => {
  const entry = /\/assets\/index-[^/]+\.js$/;
  await page.route(entry, async (route) => {
    await new Promise((done) => setTimeout(done, 11_000));
    await route.continue();
  });
  // The load event waits for the entry chunk, so do not wait for it here.
  await page.goto("/", { waitUntil: "commit" });
  const splash = page.locator("#boot-splash");
  await expect(splash.getByText(/Still loading/)).toBeVisible({
    timeout: 15_000,
  });
  await expect(splash.getByRole("alert")).toBeHidden();
  await snapOverlay(page, "boot-slow");
  await expect(
    page.getByRole("heading", { name: /^Welcome back/ }),
  ).toBeVisible({ timeout: 30_000 });
  await expect(splash).toHaveCount(0);
});

test("an entry chunk that hangs offers Retry after about 30 s, not later", async ({
  page,
}) => {
  test.setTimeout(120_000);
  const entry = /\/assets\/index-[^/]+\.js$/;
  let hang = true;
  await page.route(entry, (route) =>
    hang ? new Promise<void>(() => {}) : route.continue(),
  );
  const started = Date.now();
  await page.goto("/", { waitUntil: "commit" });
  const alert = page.locator("#boot-splash").getByRole("alert");
  const retry = alert.getByRole("button", { name: "Retry" });
  await expect(retry).toBeVisible({ timeout: 40_000 });
  expect(Date.now() - started).toBeLessThan(35_000);
  await expect(retry).toBeFocused();
  await snapCurrent(page, "boot-hang-retry");

  hang = false;
  await retry.click();
  await expect(
    page.getByRole("heading", { name: /^Welcome back/ }),
  ).toBeVisible({ timeout: 30_000 });
});

test("a session check the network drops once keeps the user signed in", async ({
  page,
  issues,
}) => {
  issues.allow(CHUNK_FAILURE);
  let dropped = 0;
  await page.route(/\/api\/auth\/me$/, (route) => {
    if (dropped++ === 0) return route.abort("internetdisconnected");
    return route.continue();
  });
  await page.goto("/");
  await expect(
    page.getByRole("heading", { name: /^Welcome back/ }),
  ).toBeVisible({ timeout: 30_000 });
  await expect(page).not.toHaveURL(/\/login/);
  expect(dropped).toBe(2);
  await expect(page.locator(".shell-toast")).toHaveCount(0);
});

test("a server that never answers the session check offers Retry, not the login page", async ({
  page,
  issues,
}) => {
  issues.allow(CHUNK_FAILURE);
  const me = /\/api\/auth\/me$/;
  await page.route(me, (route) => route.abort("internetdisconnected"));
  await page.goto("/");
  const error = page.locator('[data-test="chunk-load-error"]');
  await expect(
    error.getByText(/did not answer while checking your session/),
  ).toBeVisible({ timeout: 30_000 });
  await expect(page).not.toHaveURL(/\/login/);
  await snapOverlay(page, "session-check-unreachable");

  await page.unroute(me);
  await error.getByRole("button", { name: "Retry" }).click();
  await expect(
    page.getByRole("heading", { name: /^Welcome back/ }),
  ).toBeVisible({ timeout: 30_000 });
});
