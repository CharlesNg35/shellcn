import { appendFileSync, mkdirSync } from "node:fs";
import { join } from "node:path";
import type { Locator, Page } from "@playwright/test";
import { a11yViolations } from "../a11y";
import { connectionSpecs } from "../connections";
import { live } from "../env";
import { createConnection, openConnection, uniqueName } from "../fixtures";
import { pluginManifest } from "../manifest";
import { liveShot } from "../screens";
import {
  expandTree,
  expect,
  expectRow,
  grid,
  main,
  openTreeItem,
  test,
} from "../smoke";

// Measures detail pages and forms as a user meets them: time from the click
// to settled data, DOM size, serious/critical axe findings, and screenshots in
// both themes at 1440 and 1024 px. Each run appends one JSON line per page to
// LIVE_METRICS (default tmp/reports/detail-forms-pro.metrics.jsonl).
const phase = process.env.LIVE_PHASE ?? "run";
const metricsFile =
  process.env.LIVE_METRICS ??
  join(live.root, "tmp", "reports", "detail-forms-pro.metrics.jsonl");
mkdirSync(join(metricsFile, ".."), { recursive: true });

interface Metric {
  page: string;
  openMs?: number;
  domNodes?: number;
  a11y?: string[];
  [extra: string]: unknown;
}

function record(metric: Metric): void {
  appendFileSync(metricsFile, JSON.stringify({ phase, ...metric }) + "\n");
}

async function settled(scope: Locator): Promise<void> {
  await expect(scope.locator(".p-skeleton, [aria-busy='true']")).toHaveCount(
    0,
    { timeout: 20_000 },
  );
}

async function timed(action: () => Promise<void>): Promise<number> {
  const start = Date.now();
  await action();
  return Date.now() - start;
}

async function domNodes(scope: Locator): Promise<number> {
  return scope.evaluate((el) => el.querySelectorAll("*").length);
}

async function axe(page: Page, include: string): Promise<string[]> {
  return (await a11yViolations(page, { include })).map(
    (v) => `${v.impact} ${v.id}: ${v.targets.slice(0, 2).join(", ")}`,
  );
}

async function shots(page: Page, name: string): Promise<void> {
  for (const width of [1440, 1024]) {
    await page.setViewportSize({ width, height: 900 });
    await page.waitForTimeout(150);
    await liveShot(page, `${phase}-${name}-${width}`);
  }
  await page.setViewportSize({ width: 1440, height: 900 });
}

test("postgresql detail pages and the create-table form", async ({ page }) => {
  test.setTimeout(240_000);
  const manifest = await pluginManifest(page.request, "postgresql");
  const name = uniqueName("detail-pg");
  await createConnection(page, manifest.title, name, {
    ...connectionSpecs.postgresql.fields(),
    read_only: { toggle: false },
  });
  await openConnection(page, name);
  await expect(
    main(page).getByRole("button", { name: "Disconnect" }),
  ).toBeVisible({
    timeout: 30_000,
  });

  await expandTree(page, ["Databases"]);
  const dbOpen = await timed(async () => {
    await openTreeItem(page, "shop");
    await expect(
      main(page).getByRole("tab", { name: "Overview" }),
    ).toBeVisible();
    await settled(main(page));
  });
  record({
    page: "pg-database",
    openMs: dbOpen,
    domNodes: await domNodes(main(page)),
    a11y: await axe(page, "main"),
  });
  await shots(page, "pg-database");
  const version = main(page)
    .locator("[data-field]")
    .filter({ hasText: "Server version" });
  await version.hover();
  const copyVersion = version.getByRole("button", {
    name: "Copy Server version",
  });
  await expect(copyVersion).toHaveCSS("opacity", "1");
  // The button follows the value instead of sitting at the row's far edge.
  const userRow = main(page)
    .locator("[data-field]")
    .filter({ hasText: "User" });
  await userRow.hover();
  const gap = await userRow.evaluate((row) => {
    const value = row.querySelector("dd span")!.getBoundingClientRect();
    const copy = row
      .querySelector('button[aria-label^="Copy"]')!
      .getBoundingClientRect();
    return copy.left - value.right;
  });
  expect(gap).toBeLessThan(24);
  await liveShot(page, `${phase}-pg-database-copy-on-hover`, async () => {
    await version.hover();
    await page.waitForTimeout(250);
  });

  await expandTree(page, ["shop"]);
  await openTreeItem(page, "public");
  await main(page).getByRole("tab", { name: "Tables" }).click();
  await expectRow(page, "orders");
  const tableOpen = await timed(async () => {
    await grid(page)
      .getByRole("row")
      .filter({ hasText: "orders" })
      .first()
      .click();
    await expect(
      main(page).getByRole("tab", { name: "Columns" }),
    ).toBeVisible();
    await settled(main(page));
  });
  record({
    page: "pg-table",
    openMs: tableOpen,
    domNodes: await domNodes(main(page)),
    a11y: await axe(page, "main"),
  });
  await shots(page, "pg-table");

  await page.keyboard.press("Escape");
  await openTreeItem(page, "public");
  await main(page).getByRole("tab", { name: "Tables" }).click();
  const formOpen = await timed(async () => {
    await main(page).getByRole("button", { name: "Create table" }).click();
    await expect(
      page.getByRole("dialog", { name: /Create table/ }),
    ).toBeVisible();
  });
  const form = page.getByRole("dialog", { name: /Create table/ });
  const add = form.getByRole("button", { name: /^Add column$/i });
  for (let i = 0; i < 4; i++) await add.click();
  const body = form.locator("[data-pc-section='content']");
  const height = await body.evaluate((el) => el.scrollHeight);
  const dialogA11y = await axe(page, "[role='dialog']");
  const editor = form
    .locator('[data-test="array-table-row"]')
    .first()
    .locator("..");
  const overflow = await editor.evaluate(
    (el) => el.parentElement!.scrollWidth - el.parentElement!.clientWidth,
  );
  record({
    page: "pg-create-table",
    openMs: formOpen,
    columns: 5,
    contentHeightPx: height,
    domNodes: await domNodes(form),
    overflowPx: overflow,
    a11y: dialogA11y,
  });
  // Five columns fit one screen with every column property in view.
  expect(height).toBeLessThan(800);
  expect(overflow).toBeLessThanOrEqual(0);
  expect(dialogA11y).toEqual([]);
  await expect(form.getByRole("group", { name: "Column 5" })).toHaveCount(1);
  // Each control names its row, since the visible label is the header.
  await expect(
    form.getByRole("textbox", { name: "Name, column 2", exact: true }),
  ).toHaveCount(1);
  await expect(
    form.getByRole("switch", { name: "Nullable, column 2", exact: true }),
  ).toHaveCount(1);
  record({
    page: "pg-create-table-names",
    row2: await form.getByRole("group", { name: "Column 2" }).ariaSnapshot(),
  });
  await form.getByRole("button", { name: "Remove Column 5" }).click();
  await expect(form.getByRole("group", { name: "Column 5" })).toHaveCount(0);
  await form.getByRole("button", { name: "Create table", exact: true }).click();
  await expect(form.locator('[aria-invalid="true"]').first()).toBeVisible();
  await shots(page, "pg-create-table-invalid");
});

test("docker container detail", async ({ page, connectLive }) => {
  test.setTimeout(240_000);
  await connectLive("docker");
  await openTreeItem(page, "Containers");
  await expectRow(page, "live-logger");
  const open = await timed(async () => {
    await grid(page)
      .getByRole("row")
      .filter({ hasText: "live-logger" })
      .first()
      .click();
    await expect(
      main(page).getByRole("tab", { name: "Overview" }),
    ).toBeVisible();
    await settled(main(page));
  });
  record({
    page: "docker-container",
    openMs: open,
    domNodes: await domNodes(main(page)),
    a11y: await axe(page, "main"),
  });
  await shots(page, "docker-container");
  // An image reference stays on one line when the pane has room for it.
  const image = main(page)
    .locator("[data-field]")
    .filter({ hasText: "Image" })
    .first()
    .getByRole("button", { name: /^Open / });
  // Count rendered line boxes of the reference text itself.
  const lines = await image.evaluate((el) => {
    const range = document.createRange();
    range.selectNodeContents(el.querySelector("span")!);
    return new Set([...range.getClientRects()].map((r) => Math.round(r.top)))
      .size;
  });
  expect(lines).toBe(1);
});
