import type { Page } from "@playwright/test";
import { connectionSpecs } from "../connections";
import { live } from "../env";
import {
  createConnection,
  fieldControl,
  selectConnection,
  uniqueName,
} from "../fixtures";
import { pluginManifest } from "../manifest";
import { startPerf } from "../perf";
import { snap, snapCurrent } from "../snap";
import { expect, main, test } from "../smoke";

test.use({ video: "on" });

const pg = live.targets.postgres;

async function api<T>(
  page: Page,
  method: string,
  path: string,
  body?: unknown,
): Promise<T> {
  return page.evaluate(
    async ({ method, path, body }) => {
      const me = await fetch("/api/auth/me").then((r) => r.json());
      const res = await fetch(`/api${path}`, {
        method,
        headers: {
          "Content-Type": "application/json",
          "X-CSRF-Token": me.csrfToken,
        },
        body: body === undefined ? undefined : JSON.stringify(body),
      });
      const text = await res.text();
      if (!res.ok) throw new Error(`${method} ${path}: ${res.status} ${text}`);
      return text ? JSON.parse(text) : undefined;
    },
    { method, path, body },
  ) as Promise<T>;
}

// Seeds PostgreSQL connections through the API, a few at a time.
async function seed(page: Page, prefix: string, from: number, to: number) {
  const ids: string[] = [];
  for (let i = from; i < to; i += 25) {
    const batch = Array.from({ length: Math.min(25, to - i) }, (_, k) => i + k);
    const made = await Promise.all(
      batch.map((n) =>
        api<{ id: string }>(page, "POST", "/connections", {
          name: `${prefix}-${String(n).padStart(4, "0")}`,
          protocol: "postgresql",
          transport: "direct",
          config: {
            host: pg.host,
            port: pg.port,
            database: pg.database,
            username: pg.user,
            password: pg.password,
          },
          preserveCredentials: [],
          recording: {},
          environment: n % 10 === 0 ? "prod" : "dev",
        }),
      ),
    );
    ids.push(...made.map((c) => c.id));
  }
  return ids;
}

async function sidebarReady(
  page: Page,
): Promise<{ readyMs: number; fcpMs: number }> {
  const started = Date.now();
  await page.goto("/");
  await expect(page.locator('[data-test="connection-count"]')).toBeVisible();
  const readyMs = Date.now() - started;
  const fcpMs = await page.evaluate(
    () =>
      performance.getEntriesByName("first-contentful-paint")[0]?.startTime ??
      -1,
  );
  return { readyMs, fcpMs: Math.round(fcpMs) };
}

test("every connection stays reachable with a thousand of them", async ({
  page,
}) => {
  test.setTimeout(600_000);
  const prefix = uniqueName("perf");
  await page.goto("/");
  const ids: string[] = [];
  try {
    const baseline = await sidebarReady(page);
    ids.push(...(await seed(page, prefix, 0, 200)));
    const at200 = await sidebarReady(page);

    ids.push(...(await seed(page, prefix, 200, 1000)));
    const at1000 = await sidebarReady(page);
    const stop = await startPerf(page);
    const rendered = await page
      .getByRole("navigation", { name: "Connections" })
      .locator("[data-row-key]")
      .count();

    const nav = page.getByRole("navigation", { name: "Connections" });
    const scroller = nav.locator("[data-sidebar-scroll-region]");
    const last = nav.getByRole("button", { name: `Open ${prefix}-0999` });
    // Scroll like a user: the row must appear wherever the layout put it.
    for (let top = 0; !(await last.count()); top += 600) {
      const end = await scroller.evaluate((el, y) => {
        el.scrollTop = y;
        return el.scrollTop + el.clientHeight >= el.scrollHeight;
      }, top);
      await page.waitForTimeout(16);
      if (end && !(await last.count())) break;
    }
    await expect(last).toBeVisible();
    const jump = await stop();

    await scroller.evaluate((el) => (el.scrollTop = 0));
    const box = (await scroller.boundingBox())!;
    await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
    const stopWheel = await startPerf(page);
    for (let i = 0; i < 60; i++) {
      await page.mouse.wheel(0, 120);
      await page.waitForTimeout(16);
    }
    const wheel = await stopWheel();

    await page
      .getByRole("searchbox", { name: "Filter connections" })
      .fill(`${prefix}-0777`);
    await nav.getByRole("button", { name: `Open ${prefix}-0777` }).click();
    await expect(page).toHaveURL(new RegExp(`/c/${ids[777]}`));

    await page.keyboard.press("Control+k");
    const palette = page.locator('[data-test="command-palette"]');
    await expect(palette).toBeVisible();
    await page.keyboard.type(`${prefix}-0512`);
    await expect(
      palette.locator('[role="option"][aria-selected="true"]'),
    ).toContainText(`${prefix}-0512`);
    await page.keyboard.press("Enter");
    await expect(page).toHaveURL(new RegExp(`/c/${ids[512]}`));

    test.info().annotations.push({
      type: "perf",
      description: JSON.stringify({
        baseline,
        at200,
        at1000,
        rendered,
        jump,
        wheel,
      }),
    });
    expect(rendered).toBeLessThan(120);
  } finally {
    for (let i = 0; i < ids.length; i += 25) {
      await Promise.all(
        ids
          .slice(i, i + 25)
          .map((id) => api(page, "DELETE", `/connections/${id}`)),
      );
    }
  }
});

test("relational and cluster plugins land on their overview", async ({
  page,
  connectLive,
}) => {
  await connectLive("postgresql");
  const tabs = main(page).getByRole("tablist", { name: "Open views" });
  await expect(tabs.getByRole("tab", { selected: true })).toContainText(
    "Databases",
  );
  await snap(page, "postgres-landing");

  await connectLive("kubernetes");
  await expect(tabs.getByRole("tab", { selected: true })).toContainText(
    "Overview",
  );
  await expect(
    main(page).getByRole("treeitem", { name: "Overview", exact: true }),
  ).toBeVisible();
  await snap(page, "kubernetes-landing");
});

test("a refused connection explains itself, tests and recovers", async ({
  page,
}) => {
  const manifest = await pluginManifest(page.request, "postgresql");
  const name = uniqueName("live-refused");
  const fields = connectionSpecs.postgresql.fields();
  await createConnection(page, manifest.title, name, { ...fields, port: 1 });

  await selectConnection(page, name);
  await main(page)
    .getByRole("button", { name: "Connect", exact: true })
    .click();
  const alert = page.locator('[data-test="connect-error"]');
  await expect(alert).toContainText("Connection refused");
  await expect(page.locator('[data-test="connect-button"]')).toContainText(
    "Retry",
  );
  await snap(page, "connect-refused");

  await page.locator('[data-test="edit-connection"]').click();
  const dialog = page.getByRole("dialog", { name: /Edit connection/i });
  await dialog.locator('[data-test="test-connection"]').click();
  const result = dialog.locator('[data-test="connection-test-result"]');
  await expect(result).toContainText("Connection refused");
  await snapCurrent(page, "test-refused");

  await (await fieldControl(dialog, "port")).fill(String(pg.port));
  await dialog.locator('[data-test="test-connection"]').click();
  await expect(result).toContainText("Connection succeeded");
  await snapCurrent(page, "test-succeeded");
  await dialog.getByRole("button", { name: /Save/ }).click();
  await expect(dialog).toBeHidden();

  await page.locator('[data-test="connect-button"]').click();
  await expect(
    main(page).getByRole("button", { name: "Disconnect" }),
  ).toBeVisible({ timeout: 30_000 });
});

test("the keyboard reaches everything without stealing terminal keys", async ({
  page,
  connectLive,
}) => {
  const conn = await connectLive("ssh");
  const term = page.locator(".xterm").first();
  await expect(term).toBeVisible({ timeout: 30_000 });
  await term.click();
  await page.keyboard.press("Alt+w");
  await expect(term).toBeVisible();
  await page.keyboard.type("?");
  await expect(page.locator('[data-test="shortcuts-dialog"]')).toBeHidden();

  await page.locator("body").click({ position: { x: 5, y: 5 } });
  await page.goto("/");
  await expect(page.locator('[data-test="connection-count"]')).toBeVisible();
  await page.keyboard.press("Shift+?");
  const sheet = page.locator('[data-test="shortcuts-dialog"]');
  await expect(sheet).toBeVisible();
  await snapCurrent(page, "shortcuts");
  await page.keyboard.press("Escape");
  await expect(sheet).toBeHidden();

  await page.keyboard.press("Control+k");
  const palette = page.locator('[data-test="command-palette"]');
  await expect(palette).toBeVisible();
  await snapCurrent(page, "palette-empty");
  await page.keyboard.type(conn.name);
  await snapCurrent(page, "palette-query");
  await page.keyboard.press("Enter");
  await expect(palette).toBeHidden();
  await expect(main(page)).toContainText(conn.name);

  // Focus is in the terminal now, which keeps Ctrl+K; Ctrl+Shift+P still works.
  await page.keyboard.press("Control+Shift+P");
  await expect(palette).toBeVisible();
  await expect(palette.getByRole("combobox")).toBeFocused();
  await page.keyboard.type("open settings");
  await page.keyboard.press("Enter");
  await expect(page).toHaveURL(/\/settings/);
});

for (const width of [1920, 1280, 1024, 390]) {
  test(`the shell fits a ${width}px window`, async ({ page }) => {
    const height = width === 390 ? 844 : 900;
    await page.setViewportSize({ width, height });
    await page.goto("/");
    await expect(page.getByRole("main")).toBeVisible();
    const overflow = await page.evaluate(
      () => document.documentElement.scrollWidth - window.innerWidth,
    );
    expect(overflow).toBeLessThanOrEqual(0);
    await snap(page, `home-${width}`);

    if (width === 390) {
      await page.getByRole("button", { name: "Open navigation" }).click();
      await expect(
        page.getByRole("navigation", { name: "Connections" }),
      ).toBeVisible();
      await snapCurrent(page, `drawer-${width}`);
      await page.keyboard.press("Escape");
    } else if (width < 1280) {
      await expect(
        page.getByRole("button", { name: "Expand sidebar" }),
      ).toBeVisible();
    }

    await page.goto("/settings");
    await snap(page, `settings-${width}`);
  });
}
