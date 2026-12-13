import type { Page } from "@playwright/test";
import { a11yViolations } from "../a11y";
import { connectionSpecs } from "../connections";
import { live } from "../env";
import {
  createConnection,
  fieldControl,
  openConnection,
  pageApi as api,
  selectConnection,
  uniqueName,
} from "../fixtures";
import { pluginManifest } from "../manifest";
import { startPerf } from "../perf";
import { snap, snapCurrent } from "../snap";
import { expandTree, expect, main, openTreeItem, test } from "../smoke";

test.use({ video: "on" });

const pg = live.targets.postgres;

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
  const tabs = main(page).getByRole("group", { name: "Open views" });
  await expect(tabs.locator('[aria-current="page"]')).toContainText(
    "Databases",
  );
  await snap(page, "postgres-landing");

  await connectLive("kubernetes");
  await expect(tabs.locator('[aria-current="page"]')).toContainText("Overview");
  await expect(
    main(page).getByRole("treeitem", { name: "Overview", exact: true }),
  ).toBeVisible();
  await snap(page, "kubernetes-landing");

  await connectLive("docker");
  await expect(tabs.locator('[aria-current="page"]')).toContainText("Overview");
  await expect(
    main(page).getByText("Select an item from the tree."),
  ).toHaveCount(0);
  await snap(page, "docker-landing");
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

for (const [plugin, label] of [
  ["postgresql", "PostgreSQL"],
  ["mysql", "MySQL"],
] as const) {
  test(`${label} with a wrong password says the credentials were rejected`, async ({
    page,
  }) => {
    const manifest = await pluginManifest(page.request, plugin);
    const name = uniqueName(`live-badauth-${plugin}`);
    await createConnection(page, manifest.title, name, {
      ...connectionSpecs[plugin].fields(),
      password: "definitely-not-the-password",
    });
    await selectConnection(page, name);
    await main(page)
      .getByRole("button", { name: "Connect", exact: true })
      .click();
    const alert = page.locator('[data-test="connect-error"]');
    await expect(alert).toContainText("Authentication failed", {
      timeout: 30_000,
    });
    await snap(page, `connect-auth-${plugin}`);
  });
}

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

test("on a Mac, Option keys type text and tab keys use Ctrl", async ({
  page,
}) => {
  await page.addInitScript(() => {
    Object.defineProperty(Navigator.prototype, "platform", {
      get: () => "MacIntel",
    });
  });
  const manifest = await pluginManifest(page.request, "postgresql");
  const name = uniqueName("live-mac");
  await createConnection(
    page,
    manifest.title,
    name,
    connectionSpecs.postgresql.fields(),
  );
  await openConnection(page, name);
  await expect(
    main(page).getByRole("button", { name: "Disconnect" }),
  ).toBeVisible({ timeout: 30_000 });
  await expandTree(page, ["Databases", "shop"]);
  await openTreeItem(page, "public");
  const tabs = main(page).getByRole("group", { name: "Open views" });
  await tabs.locator("[data-active-tab]").dblclick();
  await openTreeItem(page, "shop");
  await expect(tabs.locator('[data-test="view-tab"]')).toHaveCount(2);
  const before = await tabs.locator("[data-active-tab]").getAttribute("title");

  const search = page.getByRole("searchbox", { name: "Filter connections" });
  await search.click();
  for (const key of ["Alt+Digit1", "Alt+Digit5", "Alt+KeyW", "Alt+BracketLeft"])
    await page.keyboard.press(key);
  await expect(tabs.locator('[data-test="view-tab"]')).toHaveCount(2);
  await expect(tabs.locator("[data-active-tab]")).toHaveAttribute(
    "title",
    before!,
  );

  const palette = page.locator('[data-test="command-palette"]');
  await page.keyboard.press("Control+k");
  await expect(palette).toBeHidden();
  await page.keyboard.press("Meta+k");
  await expect(palette).toBeVisible();
  await snapCurrent(page, "mac-palette");
  await page.keyboard.press("Escape");
  await expect(palette).toBeHidden();
  await expect(page.locator('[role="dialog"][aria-modal="true"]')).toHaveCount(
    0,
  );

  await tabs.locator('[data-test="view-tab"]').first().focus();
  await page.keyboard.press("Control+Digit1");
  await expect(tabs.locator('[data-test="view-tab"]').first()).toHaveAttribute(
    "aria-current",
    "page",
  );
  await page.keyboard.press("Control+Digit2");
  await expect(tabs.locator('[data-test="view-tab"]').nth(1)).toHaveAttribute(
    "aria-current",
    "page",
  );
  await page.keyboard.press("Control+KeyW");
  await expect(tabs.locator('[data-test="view-tab"]')).toHaveCount(1);

  await page.keyboard.press("Shift+?");
  const sheet = page.locator('[data-test="shortcuts-dialog"]');
  await expect(sheet).toContainText("⌘ K");
  await expect(sheet).toContainText("Ctrl W");
  await snapCurrent(page, "mac-shortcuts");
});

test("the shortcut sheet scrolls from the keyboard and passes axe", async ({
  page,
}) => {
  // Short enough that the sheet always overflows, so the scroll steps run.
  await page.setViewportSize({ width: 1280, height: 600 });
  await page.goto("/");
  await expect(page.locator('[data-test="connection-count"]')).toBeVisible();
  await page.keyboard.press("Shift+?");
  const region = page.getByRole("region", { name: "Shortcut list" });
  await expect(region).toBeVisible();
  expect(await region.evaluate((el) => el.scrollHeight > el.clientHeight)).toBe(
    true,
  );
  await region.focus();
  await page.keyboard.press("End");
  await expect
    .poll(() => region.evaluate((el) => el.scrollTop))
    .toBeGreaterThan(0);
  await expect(region.locator("dt").last()).toBeInViewport();
  await page.keyboard.press("Home");
  await expect.poll(() => region.evaluate((el) => el.scrollTop)).toBe(0);
  await expect(region.getByText("Open a column header's menu")).toBeVisible();
  for (const dark of [false, true]) {
    await page.evaluate(
      (d) => document.documentElement.classList.toggle("dark", d),
      dark,
    );
    expect(
      await a11yViolations(page, { include: '[role="dialog"]' }),
      `shortcut sheet (${dark ? "dark" : "light"})`,
    ).toEqual([]);
  }
  await snapCurrent(page, "shortcut-sheet-scrolled");
});

test("dragging in a long list moves the row picked up, and the menu moves it too", async ({
  page,
}) => {
  test.setTimeout(300_000);
  const prefix = uniqueName("drag");
  await page.goto("/");
  const ids: string[] = [];
  let folderId: string | undefined;
  type Summary = { id: string; sortOrder?: number; folderId?: string };
  const order = async () =>
    (await api<Summary[]>(page, "GET", "/connections"))
      .filter((c) => ids.includes(c.id))
      .sort((a, b) => (a.sortOrder ?? 0) - (b.sortOrder ?? 0))
      .map((c) => c.id);
  try {
    ids.push(...(await seed(page, prefix, 0, 220)));
    const folder = await api<{ id: string }>(
      page,
      "POST",
      "/connection-folders",
      { name: `${prefix}-folder`, color: "teal" },
    );
    folderId = folder.id;
    await api(page, "PUT", "/connections/layout", {
      items: ids.map((connectionId, sortOrder) => ({
        connectionId,
        sortOrder: sortOrder - 1000,
      })),
      folders: [{ folderId, sortOrder: -2000 }],
    });
    await page.evaluate(
      (id) =>
        localStorage.setItem(
          "shellcn:connection-folders:expanded",
          JSON.stringify({ [id]: true }),
        ),
      folderId,
    );
    await page.goto("/");
    const nav = page.getByRole("navigation", { name: "Connections" });
    const scroller = nav.locator("[data-sidebar-scroll-region]");
    const folderRow = nav.locator(`[data-row-key="f:${folderId}"]`);
    await expect(folderRow).toBeVisible();
    if ((await folderRow.getAttribute("aria-expanded")) !== "true") {
      await folderRow.focus();
      await page.keyboard.press("ArrowRight");
    }
    await expect(folderRow).toHaveAttribute("aria-expanded", "true");

    // Pick up the last connection at the very end of the list…
    const last = ids.at(-1)!;
    const picked = nav.locator(`[data-row-key="c:${last}"]`);
    for (let top = 0; !(await picked.count()) && top < 50_000; top += 400) {
      await scroller.evaluate((el, y) => (el.scrollTop = y), top);
      await page.waitForTimeout(16);
    }
    await picked.scrollIntoViewIfNeeded();
    await expect(picked).toBeVisible();
    expect(await scroller.evaluate((el) => el.scrollTop)).toBeGreaterThan(5000);
    const before = await order();
    const from = (await picked.boundingBox())!;
    const box = (await scroller.boundingBox())!;
    const visibleRows = () =>
      scroller.evaluate((el) => {
        const view = el.getBoundingClientRect();
        return [...el.querySelectorAll<HTMLElement>("[data-row-key]")].filter(
          (row) => {
            const r = row.getBoundingClientRect();
            return (
              r.bottom > view.top &&
              r.top < view.bottom &&
              (row.textContent ?? "").trim() !== ""
            );
          },
        ).length;
      });
    await page.mouse.move(from.x + 60, from.y + from.height / 2);
    await page.mouse.down();
    await page.mouse.move(from.x + 60, from.y + from.height / 2 - 12, {
      steps: 4,
    });
    await page.mouse.move(box.x + 60, box.y + 6, { steps: 10 });

    // …and hold it at the top edge: auto-scroll must show real rows all the
    // way up to the folder.
    let midway = 0;
    for (let i = 0; i < 400; i++) {
      await page.mouse.move(box.x + 60, box.y + 4 + (i % 2));
      await page.waitForTimeout(40);
      const top = await scroller.evaluate((el) => el.scrollTop);
      if (!midway && top < 4000) {
        midway = await visibleRows();
        await snapCurrent(page, "drag-autoscroll-midway");
      }
      if (top === 0) break;
    }
    expect(await scroller.evaluate((el) => el.scrollTop)).toBe(0);
    expect(midway).toBeGreaterThan(5);
    expect(await visibleRows()).toBeGreaterThan(5);
    await expect(folderRow).toBeVisible();

    // Drop it right under the expanded folder: it moves into the folder.
    // Like a user, nudge until the drop placeholder sits right under the folder.
    const placeholderUnderFolder = () =>
      scroller.evaluate(
        (el, key) =>
          el
            .querySelector(".connection-sidebar-sortable-ghost")
            ?.previousElementSibling?.getAttribute("data-row-key") === key,
        `f:${folderId}`,
      );
    const folderBox = (await folderRow.boundingBox())!;
    let placed = false;
    for (let i = 0; i < 24 && !placed; i++) {
      const y = folderBox.y + folderBox.height * (0.5 + (i % 12) / 8);
      await page.mouse.move(box.x + 60, y, { steps: 3 });
      await page.waitForTimeout(200);
      placed = await placeholderUnderFolder();
    }
    expect(placed).toBe(true);
    await page.mouse.up();
    await snapCurrent(page, "drag-into-folder");
    await expect
      .poll(
        async () =>
          (await api<Summary[]>(page, "GET", "/connections")).find(
            (c) => c.id === last,
          )?.folderId,
        { timeout: 10_000 },
      )
      .toBe(folderId);
    const after = await order();
    expect(after.filter((id) => id !== last)).toEqual(
      before.filter((id) => id !== last),
    );
    await expect(nav.locator("[data-drag-stand-in]")).toHaveCount(0);

    await page.goto("/");
    const row = nav.locator(`[data-row-key="c:${ids[8]}"]`);
    await expect(row).toBeVisible();
    await row.focus();
    const start = Number(await row.getAttribute("aria-posinset"));
    await page.keyboard.press("ArrowDown");
    const next = nav.locator('[role="treeitem"]:focus');
    await expect(next).toHaveAttribute("aria-posinset", String(start + 1));
    await expect(next).toHaveAttribute("aria-level", "1");
    const moving = (await next.getAttribute("data-row-key"))!.slice(2);
    expect(ids).toContain(moving);
    await page.keyboard.press("Shift+F10");
    const move = page.getByRole("menuitem", { name: "Move to folder" });
    await expect(move).toBeVisible();
    for (
      let i = 0;
      i < 8 && (await move.getAttribute("data-p-focused")) !== "true";
      i++
    ) {
      await page.keyboard.press("ArrowDown");
    }
    await expect(move).toHaveAttribute("data-p-focused", "true");
    await page.keyboard.press("ArrowRight");
    const target = page.getByRole("menuitem", { name: `${prefix}-folder` });
    await expect(target).toBeVisible();
    for (
      let i = 0;
      i < 20 && (await target.getAttribute("data-p-focused")) !== "true";
      i++
    ) {
      await page.keyboard.press("ArrowDown");
    }
    await page.keyboard.press("Enter");
    await expect(page.getByText("Connection moved")).toBeVisible();
    await snapCurrent(page, "moved-to-folder");
    const moved = (await api<Summary[]>(page, "GET", "/connections")).find(
      (c) => c.id === moving,
    );
    expect(moved?.folderId).toBe(folderId);
  } finally {
    if (folderId) await api(page, "DELETE", `/connection-folders/${folderId}`);
    for (let i = 0; i < ids.length; i += 25) {
      await Promise.all(
        ids
          .slice(i, i + 25)
          .map((id) => api(page, "DELETE", `/connections/${id}`)),
      );
    }
  }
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

for (const [width, height] of [
  [1440, 900],
  [1280, 900],
  [1024, 768],
  [720, 450],
]) {
  test(`a connection workspace at ${width}x${height} keeps the panel readable`, async ({
    page,
    connectLive,
  }) => {
    await connectLive("postgresql");
    await expandTree(page, ["Databases", "shop", "public"]);
    await openTreeItem(page, "customers");
    await page.setViewportSize({ width, height });
    const title = main(page).getByRole("heading", { level: 2 }).first();
    await expect(title).toBeVisible();
    const overflow = await page.evaluate(
      () => document.documentElement.scrollWidth - window.innerWidth,
    );
    expect(overflow).toBeLessThanOrEqual(0);
    const rows = await main(page)
      .getByRole("grid")
      .last()
      .evaluate((grid) => {
        const box = (
          grid.closest('[data-pc-section="tablecontainer"]') ?? grid
        ).getBoundingClientRect();
        const bottom = Math.min(
          box.bottom,
          document.documentElement.clientHeight,
        );
        return [...grid.querySelectorAll("tbody tr")].filter((tr) => {
          const r = tr.getBoundingClientRect();
          return r.height > 0 && r.top >= box.top && r.bottom <= bottom;
        }).length;
      });
    if (height <= 450) expect(rows).toBeGreaterThanOrEqual(6);
    test
      .info()
      .annotations.push({ type: "visible-rows", description: String(rows) });
    console.log(`visible rows at ${width}x${height}: ${rows}`);
    await snap(page, `workspace-${width}x${height}`);

    const tree = main(page).getByRole("tree").first();
    const hide = page.getByRole("button", { name: "Hide resource tree" });
    if (await hide.isVisible()) {
      await hide.click();
      await expect(tree).toBeHidden();
      await page.keyboard.press("Alt+Backslash");
      await expect(tree).toBeVisible();
    }
  });
}

test("the sidebar stays open below 1280px once pinned, across reloads", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1100, height: 800 });
  await page.goto("/");
  await page.getByRole("button", { name: "Expand sidebar" }).click();
  await page.getByRole("button", { name: "Pin sidebar open" }).click();
  await page.reload();
  const sidebar = page.locator('[data-test="app-sidebar"]');
  await expect(
    page.getByRole("button", { name: "Unpin sidebar" }),
  ).toBeVisible();
  await expect(sidebar.getByRole("link", { name: "ShellCN" })).toBeVisible();
  await expect(sidebar.getByText("ShellCN", { exact: true })).toBeHidden();
  expect((await sidebar.boundingBox())?.width ?? 0).toBeGreaterThan(200);
  await snap(page, "sidebar-pinned-1100");
  await page.getByRole("button", { name: "Unpin sidebar" }).click();
  await expect(
    page.getByRole("button", { name: "Expand sidebar" }),
  ).toBeVisible();
});

test("Settings density and page size change an open table", async ({
  page,
}) => {
  test.setTimeout(180_000);
  const manifest = await pluginManifest(page.request, "postgresql");
  const name = uniqueName("live-prefs");
  await createConnection(
    page,
    manifest.title,
    name,
    connectionSpecs.postgresql.fields(),
  );
  await page.evaluate(() => localStorage.removeItem("shellcn.preferences"));
  await openConnection(page, name);
  await expect(
    main(page).getByRole("button", { name: "Disconnect" }),
  ).toBeVisible({ timeout: 30_000 });
  await expandTree(page, ["Databases", "shop", "public"]);
  const firstPage = page.waitForResponse((r) => /[?&]limit=50\b/.test(r.url()));
  await openTreeItem(page, "customers");
  await firstPage;
  const table = main(page).getByRole("grid").last();
  const density = main(page).locator('[data-test="table-density"]');
  await expect(density).toHaveAttribute("aria-pressed", "false");
  const rowHeight = async () =>
    (await table.getByRole("row").nth(1).boundingBox())!.height;
  const comfortable = await rowHeight();

  await page.getByRole("link", { name: "Settings", exact: true }).click();
  await expect(page).toHaveURL(/\/settings/);
  await page
    .locator('[data-test="pref-density"]')
    .getByRole("button", { name: "Compact" })
    .click();
  await page.locator("#pref-page-size").click();
  await page.getByRole("option", { name: "100 rows" }).click();
  await snapCurrent(page, "settings-compact-100");

  await page.goBack();
  await expect(density).toHaveAttribute("aria-pressed", "true");
  await expect
    .poll(rowHeight, { timeout: 10_000 })
    .toBeLessThan(comfortable - 4);
  await expect(main(page).getByText(/^1\s*[–-]\s*100$/)).toBeVisible();
  await snapCurrent(page, "table-compact-100");
  await page.evaluate(() => localStorage.removeItem("shellcn.preferences"));
});

test("a changed SSH host key is a server identity warning with a deliberate trust path", async ({
  page,
}) => {
  test.setTimeout(120_000);
  const ssh = live.targets.ssh;
  const name = uniqueName("live-keychanged");
  await page.goto("/");
  const pinned = `SHA256:${"A".repeat(43)}`;
  await api(page, "POST", "/connections", {
    name,
    protocol: "ssh",
    transport: "direct",
    config: {
      host: ssh.host,
      port: ssh.port,
      user: ssh.user,
      password: ssh.password,
      host_key: pinned,
    },
    preserveCredentials: [],
    recording: {},
    environment: "dev",
  });
  await openConnection(page, name);
  const card = main(page);
  await expect(card.getByText("Server identity changed")).toBeVisible({
    timeout: 30_000,
  });
  await expect(card.getByText("This may be an attack")).toBeVisible();
  await expect(card.getByTestId("trust-expected")).toContainText(pinned);
  await expect(card.getByTestId("trust-fingerprint")).toContainText(
    /SHA256:[A-Za-z0-9+/]{43}/,
  );
  await expect(card.getByText("Authentication failed")).toHaveCount(0);
  await snapCurrent(page, "host-key-changed");
  await card
    .getByRole("button", { name: "Trust the new host key and connect" })
    .click();
  await expect(card.getByRole("button", { name: "Disconnect" })).toBeVisible({
    timeout: 30_000,
  });
});

test("home keeps connections that need attention across reloads", async ({
  page,
}) => {
  test.setTimeout(120_000);
  const name = uniqueName("live-attention");
  await page.goto("/");
  await api(page, "POST", "/connections", {
    name,
    protocol: "postgresql",
    transport: "direct",
    config: {
      host: pg.host,
      port: 1,
      database: pg.database,
      username: pg.user,
      password: pg.password,
    },
    preserveCredentials: [],
    recording: {},
    environment: "dev",
  });
  await openConnection(page, name);
  await expect(
    main(page).getByText("Connection refused", { exact: true }),
  ).toBeVisible({
    timeout: 30_000,
  });
  await page.goto("/");
  await page.reload();
  const health = page.locator('[data-test="home-health"]');
  await expect(health.locator("[data-home-connection]").first()).toBeVisible();
  const showAll = health.getByRole("button", { name: /^Show all \d+$/ });
  if (await showAll.count()) await showAll.click();
  const card = health
    .locator("[data-home-connection]")
    .filter({ hasText: name });
  await expect(card).toContainText("Connection refused");
  await expect(health.getByText("Idle", { exact: true })).toHaveCount(0);
  const stat = page
    .locator("dl > div")
    .filter({ has: page.getByText("Need attention", { exact: true }) });
  await expect(stat.locator("dd")).not.toHaveText("0");
  await snap(page, "home-attention-after-reload");
});

test("a palette action runs once and never replays when the workspace comes back", async ({
  page,
  connectLive,
}) => {
  test.setTimeout(180_000);
  const conn = await connectLive("docker");
  const shellDialog = page
    .getByRole("dialog")
    .filter({ hasText: "Docker Shell" })
    .filter({ hasNot: page.locator('[data-test="command-palette"]') });

  await page.keyboard.press("ControlOrMeta+k");
  const palette = page.locator('[data-test="command-palette"]');
  await expect(palette).toBeVisible();
  await page.keyboard.insertText("Docker Shell");
  await page.keyboard.press("Enter");
  await expect(shellDialog).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(shellDialog).toBeHidden();

  await main(page).getByRole("button", { name: "Disconnect" }).click();
  await expect(
    main(page).getByRole("button", { name: "Connect", exact: true }),
  ).toBeVisible({ timeout: 30_000 });
  await page.getByRole("link", { name: "Settings", exact: true }).click();
  await expect(page).toHaveURL(/\/settings/);

  await selectConnection(page, conn.name, { goto: false });
  await main(page)
    .getByRole("button", { name: "Connect", exact: true })
    .click();
  await expect(
    main(page).getByRole("button", { name: "Disconnect" }),
  ).toBeVisible({ timeout: 30_000 });
  await page.waitForTimeout(1500);
  await expect(shellDialog).toHaveCount(0);
  await snapCurrent(page, "palette-action-not-replayed");
});

test("a tree node opens its own menu from the mouse and the keyboard", async ({
  page,
  connectLive,
}) => {
  await connectLive("postgresql");
  await expandTree(page, ["Databases", "shop", "public"]);
  const node = main(page)
    .getByRole("treeitem", { name: "customers", exact: true })
    .first();
  await node.getByText("customers", { exact: true }).first().click({
    button: "right",
  });
  const menu = page.locator('[data-test="grid-context-menu"]');
  await expect(
    menu.getByRole("menuitem", { name: "Open", exact: true }),
  ).toBeVisible();
  await snapCurrent(page, "tree-node-menu");
  await page.keyboard.press("Escape");
  await expect(menu).toBeHidden();
  await expect(node).toBeFocused();

  await node.getByText("customers", { exact: true }).first().click({
    button: "right",
  });
  await menu.getByRole("menuitem", { name: "Open in a new tab" }).click();
  const tabs = main(page).getByRole("group", { name: "Open views" });
  const opened = tabs.locator('[data-active-tab="true"]');
  await expect(opened).toContainText("customers");
  await expect(opened).not.toHaveAttribute("data-preview-tab", "true");

  const shop = main(page)
    .getByRole("treeitem", { name: "shop", exact: true })
    .first();
  await shop.focus();
  await page.keyboard.press("Shift+F10");
  const popup = page.locator('[data-test="grid-row-menu"]');
  await expect(popup.getByRole("menuitem", { name: "Refresh" })).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(popup).toBeHidden();
  await expect(shop).toBeFocused();
});
