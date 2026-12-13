import type { Page } from "@playwright/test";
import { snapCurrent } from "../snap";
import {
  expandTree,
  expect,
  expectRow,
  grid,
  main,
  openTreeItem,
  test,
} from "../smoke";

const WIDTHS = [1024, 1440, 1920];

interface Fit {
  // Data columns the view's right edge cuts into a sliver.
  cutHeads: string[];
  // Badges, numbers and short text clipped inside their own cell.
  clipped: string[];
  hint: boolean;
  // Height of the table toolbar; one row is about 49 px.
  toolbarPx: number;
}

// fit reads what a user sees: which headers the viewport cuts and which
// short values (badges, numbers, enums) do not fit their cell. Long text
// clips by design: it gives its width up so the columns after it stay visible.
async function fit(page: Page): Promise<Fit> {
  const out = await main(page)
    .locator('[data-test="grid-scroller"]')
    .last()
    .evaluate((scroller) => {
      // The view ends where the sticky row-menu column starts.
      const box = scroller.getBoundingClientRect();
      const edge = Math.min(
        box.left + scroller.clientWidth,
        ...[
          ...scroller.querySelectorAll<HTMLElement>(
            'thead th[data-sticky="right"]',
          ),
        ].map((th) => th.getBoundingClientRect().left),
      );
      const cutHeads = [
        ...scroller.querySelectorAll<HTMLElement>("thead th[data-col-head]"),
      ]
        .filter((th) => {
          const r = th.getBoundingClientRect();
          return r.left < edge && r.right > edge + 1;
        })
        .map((th) => th.dataset.colHead ?? "");
      const clipped: string[] = [];
      for (const td of scroller.querySelectorAll<HTMLElement>(
        "tbody tr:nth-child(-n+20) td[data-col]",
      )) {
        const tag = td.querySelector<HTMLElement>('[data-pc-name="tag"]');
        const text = td.querySelector<HTMLElement>("[data-cell-text]");
        const el = tag ?? text;
        if (!el) continue;
        if (td.getBoundingClientRect().right > edge) continue;
        const natural = el.scrollWidth;
        const cut =
          el.scrollWidth > el.clientWidth + 1 ||
          el.getBoundingClientRect().right >
            td.getBoundingClientRect().right + 1;
        if (cut && natural <= 140) clipped.push(td.dataset.col ?? "");
      }
      return { cutHeads, clipped: [...new Set(clipped)] };
    });
  const hint = await page.locator('[data-test="scroll-hint"]').isVisible();
  const toolbar = main(page).locator('[data-test="table-toolbar"]').last();
  const toolbarPx = (await toolbar.count())
    ? Math.round((await toolbar.boundingBox())?.height ?? 0)
    : 0;
  return { ...out, hint, toolbarPx };
}

async function sweep(page: Page, name: string): Promise<Fit[]> {
  const fits: Fit[] = [];
  for (const width of WIDTHS) {
    await page.setViewportSize({ width, height: 900 });
    await page.waitForTimeout(250);
    const f = await fit(page);
    console.log(`[fit] ${name}@${width}: ${JSON.stringify(f)}`);
    await snapCurrent(page, `${name}-${width}`);
    expect(f.clipped, `${name}@${width} clips short values`).toEqual([]);
    // A column is fully shown or wholly past the edge behind the hint,
    // never a sliver; the toolbar stays one row.
    expect(f.cutHeads, `${name}@${width} cuts a column`).toEqual([]);
    expect(f.toolbarPx, `${name}@${width} toolbar rows`).toBeLessThan(56);
    fits.push(f);
  }
  return fits;
}

test("column sizing: mysql processlist keeps State on screen", async ({
  page,
  connectLive,
}) => {
  await connectLive("mysql");
  await openTreeItem(page, "Server activity");
  await main(page).getByRole("tab", { name: "Processlist" }).click();
  await main(page).getByRole("switch", { name: "Hide sleeping" }).click();
  await expectRow(page, "Daemon");
  // State is the column a reader scans; long Query text must not push it off.
  const state = grid(page).locator('thead th[data-col-head="state"]');
  for (const width of WIDTHS.slice(1)) {
    await page.setViewportSize({ width, height: 900 });
    await expect(state).toBeInViewport({ ratio: 1 });
  }
  await sweep(page, "mysql-processlist");
});

test("column sizing: postgresql sessions and a wide table", async ({
  page,
  connectLive,
}) => {
  await connectLive("postgresql");
  await openTreeItem(page, "Server activity");
  await main(page).getByRole("tab", { name: "Sessions" }).click();
  await expect(grid(page).locator("tbody tr").first()).toBeVisible();
  await sweep(page, "pg-sessions");

  await expandTree(page, ["Databases", "shop", "public"]);
  await openTreeItem(page, "wide_table");
  await expectRow(page, "value 1");
  const fits = await sweep(page, "pg-wide-table");
  for (const f of fits) expect(f.hint).toBe(true);

  // A dragged width is remembered per table; a double-click on the border
  // and "Autofit all columns" both bring the fitted width back.
  const first = grid(page).locator("thead th[data-col-head]").nth(1);
  const width = async () => Math.round((await first.boundingBox())!.width);
  const fitted = await width();
  const handle = first.locator('[data-test="column-resize-handle"]');
  async function drag(): Promise<void> {
    const box = (await handle.boundingBox())!;
    await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
    await page.mouse.down();
    await page.mouse.move(box.x + 200, box.y + box.height / 2, { steps: 5 });
    await page.mouse.up();
    await expect.poll(width).toBeGreaterThan(fitted + 150);
  }
  await drag();
  const dragged = await width();
  await page.reload();
  await main(page)
    .getByRole("button", { name: "Connect", exact: true })
    .click();
  await expandTree(page, ["Databases", "shop", "public"]);
  await openTreeItem(page, "wide_table");
  await expectRow(page, "value 1");
  await expect.poll(width).toBe(dragged);
  await handle.dblclick();
  await expect.poll(width).toBe(fitted);

  await drag();
  await main(page).locator('[data-test="column-chooser"]').click();
  await page.locator('[data-test="column-autofit-all"]').click();
  await page.keyboard.press("Escape");
  await expect.poll(width).toBe(fitted);
});

test("column sizing: docker containers", async ({ page, connectLive }) => {
  await connectLive("docker");
  await openTreeItem(page, "Containers");
  await expectRow(page, "live-idle");
  await sweep(page, "docker-containers");
  // Short of room the secondary controls fold to icons, then into one menu;
  // the toolbar stays one row and Columns stays reachable either way.
  const toolbar = main(page).locator('[data-test="table-toolbar"]');
  const more = main(page).locator('[data-test="table-more"]');
  const chooser = main(page).locator('[data-test="column-chooser"]');
  for (const width of [860, 700]) {
    await page.setViewportSize({ width, height: 900 });
    await expect(main(page).getByPlaceholder("Filter…")).toBeVisible();
    await expect
      .poll(async () => (await toolbar.boundingBox())?.height ?? 0)
      .toBeLessThan(56);
    if (await more.isVisible()) {
      await more.click();
      const menu = page.locator('[data-test="table-more-menu"]');
      await expect(
        menu.getByRole("menuitem", { name: "Refresh" }),
      ).toBeVisible();
      await menu.getByRole("menuitem", { name: "Columns…" }).click();
    } else {
      await chooser.click();
    }
    await expect(page.getByRole("listbox").first()).toBeVisible();
    await snapCurrent(page, `docker-containers-${width}-columns`);
    await page.keyboard.press("Escape");
  }
  await page.setViewportSize({ width: 1440, height: 900 });
  await expect(more).toBeHidden();
  await expect(chooser).toBeVisible();
});

test("column sizing: kubernetes pods", async ({ page, connectLive }) => {
  await connectLive("kubernetes");
  await expandTree(page, ["Workloads"]);
  await openTreeItem(page, "Pods");
  await expectRow(page, "live-web");
  await sweep(page, "k8s-pods");
});

test("column sizing: a table in an overview card is compact", async ({
  page,
  connectLive,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await connectLive("kubernetes");
  await openTreeItem(page, "Overview");
  const card = main(page)
    .locator("section, article, [data-cell]")
    .filter({ has: page.locator('[data-test="data-grid"]') })
    .first();
  await expect(card.locator("tbody tr").first()).toBeVisible({
    timeout: 30_000,
  });
  await expect(card.getByRole("columnheader").first()).toBeVisible();
  await expect(card.getByRole("textbox", { name: "Filter rows" })).toHaveCount(
    0,
  );
  await expect(card.locator('[data-pc-name="paginator"]')).toHaveCount(0);
  await snapCurrent(page, "k8s-overview-compact-1440");
});
