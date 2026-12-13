import type { Page } from "@playwright/test";
import { createLiveConnection } from "../connections";
import { expect, test } from "../fixtures";
import {
  activateWorkbenchTab,
  clickTreeItem,
  closeAllWorkbenchTabs,
  heapUsedAfterGC,
  openSqlTab,
  openWorkspace,
  serverStats,
  sqlRunButton,
  trackWebSockets,
} from "../lifecycle-helpers";

let pgA = "";
let pgB = "";
let my = "";

const PG_TABS = [
  "customers",
  "orders",
  "edge_types",
  "wide_table",
  "empty_table",
  "live_seed_done",
  "public",
  "analytics",
  "shop",
  "postgres",
  "Databases",
];
const MYSQL_TABS = [
  "customers",
  "orders",
  "edge_types",
  "empty_table",
  "live_seed_done",
  "revenue_by_country",
  "shop",
];

test.beforeAll(async ({ browser }) => {
  const page = await browser.newPage();
  pgA = (await createLiveConnection(page, "postgresql")).name;
  pgB = (await createLiveConnection(page, "postgresql")).name;
  my = (await createLiveConnection(page, "mysql")).name;
  await page.close();
});

async function expandDatabase(page: Page, schema?: string): Promise<void> {
  await clickTreeItem(page, "Databases");
  await clickTreeItem(page, "shop");
  if (schema) await clickTreeItem(page, schema);
}

test("closing every live SQL tab returns browser and server to baseline", async ({
  page,
  request,
}) => {
  test.setTimeout(420_000);
  await page.addInitScript(() =>
    localStorage.setItem("shellcn:live-session-budget", "200"),
  );
  const sockets = trackWebSockets(page);
  await page.goto("/");

  for (const name of [pgA, pgB, my]) await openWorkspace(page, name);
  await openWorkspace(page, pgA);
  await expandDatabase(page, "public");
  await openSqlTab(page, "customers");
  await closeAllWorkbenchTabs(page);
  await expect.poll(() => sockets.live(), { timeout: 15_000 }).toBe(0);

  const baseline = {
    browser: sockets.live(),
    server: await serverStats(request),
    heap: await heapUsedAfterGC(page),
  };

  for (const name of [pgA, pgB]) {
    await openWorkspace(page, name);
    await expandDatabase(page, "public");
    for (const label of PG_TABS) await openSqlTab(page, label);
  }
  await openWorkspace(page, my);
  await expandDatabase(page);
  for (const label of MYSQL_TABS) await openSqlTab(page, label);
  const opened = PG_TABS.length * 2 + MYSQL_TABS.length;
  await expect
    .poll(() => sockets.live(), { timeout: 20_000 })
    .toBe(baseline.browser + opened);
  await expect
    .poll(async () => (await serverStats(request)).ws, { timeout: 20_000 })
    .toBe(baseline.server.ws + opened);
  for (const name of [pgA, pgB, my]) {
    await openWorkspace(page, name);
    expect(await closeAllWorkbenchTabs(page)).toBeGreaterThan(0);
  }
  await expect
    .poll(() => sockets.live(), { timeout: 20_000 })
    .toBe(baseline.browser);
  await expect
    .poll(async () => (await serverStats(request)).ws, { timeout: 20_000 })
    .toBe(baseline.server.ws);
  await expect
    .poll(async () => (await serverStats(request)).goroutines, {
      timeout: 30_000,
    })
    .toBeLessThanOrEqual(baseline.server.goroutines + 10);
  await expect
    .poll(() => heapUsedAfterGC(page), { timeout: 30_000 })
    .toBeLessThanOrEqual(baseline.heap * 1.3 + 4 * 1024 * 1024);
});

test("exceeding the live-session budget visibly disconnects the least recently used tab", async ({
  page,
}) => {
  const sockets = trackWebSockets(page);
  await page.goto("/");
  await page.getByRole("link", { name: "Settings" }).click();
  const budget = page.getByLabel("Live sessions kept connected");
  await budget.fill("2");
  await budget.press("Tab");
  await expect(budget).toHaveValue("2");

  await openWorkspace(page, pgB);
  await expandDatabase(page, "public");
  await openSqlTab(page, "customers");
  await openSqlTab(page, "orders");
  await openSqlTab(page, "edge_types");

  await expect(
    page.getByText("Disconnected “public.customers · SQL” to save resources"),
  ).toBeVisible();
  await expect.poll(() => sockets.live(), { timeout: 10_000 }).toBe(2);

  await activateWorkbenchTab(page, "customers");
  const main = page.getByRole("main");
  await expect(main.getByText("Disconnected to save resources")).toBeVisible();
  await expect(sqlRunButton(page)).toBeDisabled();
  await main.getByRole("button", { name: "Reconnect" }).click();
  await expect(sqlRunButton(page)).toBeEnabled();
  await sqlRunButton(page).click();
  await expect(main.getByText("user1@example.test").first()).toBeVisible();
  await expect(
    page.getByText("Disconnected “public.orders · SQL” to save resources"),
  ).toBeVisible();
});

test("open tabs are restored after a reload and reconnect only when shown", async ({
  page,
}) => {
  page.on("dialog", (dialog) => void dialog.accept());
  await page.goto("/");
  await openWorkspace(page, pgA);
  await expandDatabase(page, "public");
  await openSqlTab(page, "customers");
  await openSqlTab(page, "orders");

  await page.reload();
  const sockets = trackWebSockets(page);
  await openWorkspace(page, pgA);
  const main = page.getByRole("main");
  const tab = (label: string) =>
    main.locator(`[data-test="view-tab"][title^="${label} -"]`);
  await expect(tab("customers")).toBeVisible();
  await expect(tab("orders")).toBeVisible();
  await expect(main.getByRole("tab", { name: "Data" })).toBeVisible();
  expect(sockets.opened(/postgresql\.query/)).toBe(0);

  await main.getByRole("tab", { name: "SQL" }).click();
  await expect(sqlRunButton(page)).toBeEnabled();
  expect(sockets.opened(/postgresql\.query/)).toBe(1);

  await activateWorkbenchTab(page, "customers");
  await main.getByRole("tab", { name: "SQL" }).click();
  await expect(sqlRunButton(page)).toBeEnabled();
  expect(sockets.opened(/postgresql\.query/)).toBe(2);
});

test("a restored table detail refetches its row and keeps its tabs and actions", async ({
  page,
}) => {
  await page.goto("/");
  await openWorkspace(page, pgB);
  await expandDatabase(page, "public");
  await clickTreeItem(page, "edge_types");
  const main = page.getByRole("main");
  await expect(main.getByText("public.edge_types").first()).toBeVisible();

  const refetch = page.waitForResponse(
    (res) =>
      res.url().includes("/x/postgresql.tables.list") &&
      res.url().includes("p.database=shop") &&
      res.url().includes("p.schema=public"),
  );
  await page.reload();
  await openWorkspace(page, pgB);
  expect((await refetch).status()).toBe(200);

  await expect(main.getByText("public.edge_types").first()).toBeVisible();
  for (const tab of [
    "Data",
    "Columns",
    "Indexes",
    "Constraints",
    "DDL",
    "SQL",
  ]) {
    await expect(
      main.getByRole("tab", { name: tab, exact: true }),
    ).toBeVisible();
  }
  for (const action of ["Rename table", "Danger zone"]) {
    await expect(main.getByRole("button", { name: action })).toBeVisible();
  }
});
