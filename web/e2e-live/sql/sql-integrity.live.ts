import type { Locator, Page } from "@playwright/test";
import { live } from "../env";
import { snap, snapCurrent } from "../snap";
import {
  activateWorkbenchTab,
  openSqlTab as openWorkbenchSqlTab,
} from "../lifecycle-helpers";
import {
  createConnection,
  expect,
  openConnection,
  test,
  uniqueName,
} from "../fixtures";

// A zone west of UTC makes any browser-side date shift visible.
test.use({ timezoneId: "America/New_York" });
test.describe.configure({ mode: "serial" });

const pg = live.targets.postgres;
const my = live.targets.mysql;
const readOnlyPg = uniqueName("live-pg-ro");
const writablePg = uniqueName("live-pg-rw");
const writableMy = uniqueName("live-my-rw");
const EXACT_ID = "9007199254740993";
const LABEL = "  leading and trailing  ";

async function openTreeItem(page: Page, path: string[]): Promise<void> {
  const tree = page.getByRole("tree");
  for (const label of path.slice(0, -1)) {
    const item = tree.getByRole("treeitem", { name: label, exact: true });
    await item.first().waitFor();
    if ((await item.first().getAttribute("aria-expanded")) !== "true") {
      await item.first().locator("button").first().click();
    }
  }
  await tree
    .getByRole("treeitem", { name: path.at(-1)!, exact: true })
    .first()
    .click();
}

async function runSql(page: Page, sql: string, confirm = false) {
  const main = page.getByRole("main");
  await main.getByRole("textbox", { name: "SQL editor" }).click();
  await page.keyboard.press("ControlOrMeta+a");
  await page.keyboard.insertText(sql);
  // Close the keyword completion popup so it never covers the editor.
  await page.keyboard.press("Escape");
  await main.getByRole("button", { name: "Run query" }).click();
  if (confirm) {
    const dialog = page.getByRole("dialog", { name: "Confirm execution" });
    await dialog.getByRole("button", { name: "Run query" }).click();
    await expect(dialog).toBeHidden();
  }
}

function results(page: Page): Locator {
  return page.getByRole("main").getByRole("table").last();
}

async function expectSingleValue(page: Page, value: string): Promise<void> {
  await expect(
    results(page).getByRole("cell", { name: value, exact: true }),
  ).toBeVisible();
}

async function openSqlTab(page: Page, connection: string, path: string[]) {
  await openConnection(page, connection);
  await openTreeItem(page, path);
  await page.getByRole("main").getByRole("tab", { name: "SQL" }).click();
  await expect(
    page.getByRole("main").getByRole("textbox", { name: "SQL editor" }),
  ).toBeVisible();
}

test.beforeAll(async ({ browser }) => {
  const page = await browser.newPage();
  const base = {
    host: pg.host,
    port: pg.port,
    database: pg.database,
    username: pg.user,
    password: pg.password,
  };
  await createConnection(page, "PostgreSQL", readOnlyPg, base);
  await createConnection(page, "PostgreSQL", writablePg, {
    ...base,
    read_only: { toggle: false },
    row_limit: 50,
  });
  await createConnection(page, "MySQL / MariaDB", writableMy, {
    host: my.host,
    port: my.port,
    database: "mysql",
    username: my.user,
    password: my.password,
    read_only: { toggle: false },
  });
  await page.close();
});

test.describe("PostgreSQL", () => {
  const table = ["Databases", "shop", "public", "edge_types"];

  test("read-only mode blocks writes hidden inside reads", async ({ page }) => {
    await openSqlTab(page, readOnlyPg, table);
    for (const sql of [
      "WITH d AS (DELETE FROM edge_types RETURNING 1) SELECT * FROM d",
      "SELECT setval('wide_table_id_seq', 1)",
      "/* note */ SELECT 1; DELETE FROM edge_types",
      `SELECT "set_config"('default_transaction_read_only', 'off', false)`,
      `SELECT pg_catalog."pg_terminate_backend"(0)`,
      "BEGIN",
    ]) {
      await runSql(page, sql);
      await expect(page.getByRole("main").getByRole("alert")).toContainText(
        "read-only",
      );
    }
    await runSql(page, "SELECT count(*)::text AS n FROM edge_types");
    await expectSingleValue(page, "4");
  });

  test("statements of one tab share a session and a transaction", async ({
    page,
  }) => {
    await openSqlTab(page, writablePg, table);
    const openTransaction = page
      .getByRole("main")
      .getByText("Open transaction", { exact: true });
    await runSql(page, "BEGIN; SELECT 1");
    await expect(openTransaction).toBeVisible();
    await runSql(page, "ROLLBACK");
    await expect(openTransaction).toBeHidden();
    await runSql(
      page,
      "BEGIN; UPDATE edge_types SET label = 'tx-leak' WHERE id = 3; ROLLBACK;",
      true,
    );
    await expect(
      page.getByRole("main").getByRole("tab", { name: /^3 · / }),
    ).toBeVisible();
    await runSql(
      page,
      "SELECT count(*)::text FROM edge_types WHERE label = 'tx-leak'",
    );
    await expectSingleValue(page, "0");
    await runSql(page, "SET application_name = 'live-pinned'");
    await runSql(page, "SELECT current_setting('application_name') AS app");
    await expectSingleValue(page, "live-pinned");
  });

  test("an open transaction holds its tab and the connection open", async ({
    page,
  }) => {
    await openSqlTab(page, writablePg, table);
    const main = page.getByRole("main");
    const openTransaction = main.getByText("Open transaction", { exact: true });
    await runSql(
      page,
      "BEGIN; UPDATE edge_types SET label = 'close-guard' WHERE id = 3",
      true,
    );
    await expect(openTransaction).toBeVisible();
    await snap(page, "open transaction tag");

    await main.getByRole("button", { name: "Disconnect" }).click();
    const disconnect = page.getByRole("alertdialog", {
      name: "Disconnect with unsaved work?",
    });
    await expect(disconnect).toContainText("open transaction");
    await snapCurrent(page, "disconnect prompt");
    await disconnect.getByRole("button", { name: "Keep open" }).click();
    await expect(openTransaction).toBeVisible();

    const closeTab = main.getByRole("button", { name: /^Close .*edge_types/ });
    await closeTab.click();
    const prompt = page.getByRole("alertdialog", { name: "Close this tab?" });
    await expect(prompt).toContainText("open transaction");
    await snapCurrent(page, "close tab prompt");
    await prompt.getByRole("button", { name: "Keep open" }).click();
    await expect(openTransaction).toBeVisible();

    await closeTab.click();
    await prompt.getByRole("button", { name: "Close tab" }).click();
    await expect(
      page.getByText("Open transaction rolled back", { exact: true }),
    ).toBeVisible();
    await snap(page, "rolled back on close");

    await openSqlTab(page, writablePg, table);
    await runSql(
      page,
      "SELECT count(*)::text FROM edge_types WHERE label = 'close-guard'",
    );
    await expectSingleValue(page, "0");
  });

  // A preview tab that starts holding state is pinned at once, so the next
  // table opens beside it instead of replacing it.
  test("a tab opened as a preview with an open transaction is kept when another table opens", async ({
    page,
  }) => {
    await openSqlTab(page, writablePg, table);
    const main = page.getByRole("main");
    const openTransaction = main.getByText("Open transaction", { exact: true });
    await runSql(
      page,
      "BEGIN; UPDATE edge_types SET label = 'preview-guard' WHERE id = 3",
      true,
    );
    await expect(openTransaction).toBeVisible();

    await openTreeItem(page, ["Databases", "shop", "public", "customers"]);
    await expect(
      main.getByRole("button", { name: /^Close .*customers/ }),
    ).toBeVisible();
    await expect(
      main.getByRole("button", { name: /^Close .*edge_types/ }),
    ).toBeVisible();
    await expect(
      page.getByText("Open transaction rolled back", { exact: true }),
    ).toHaveCount(0);
    await snap(page, "guarded preview kept");

    await activateWorkbenchTab(page, "edge_types");
    await expect(openTransaction).toBeVisible();
    await runSql(page, "ROLLBACK");
    await expect(openTransaction).toBeHidden();
  });

  test("a tab with an open transaction is never disconnected to save resources", async ({
    page,
  }) => {
    await page.goto("/");
    await page.getByRole("link", { name: "Settings" }).click();
    const budget = page.getByLabel("Live sessions kept connected");
    await budget.fill("2");
    await budget.press("Tab");
    await expect(budget).toHaveValue("2");

    await openSqlTab(page, writablePg, table);
    await openWorkbenchSqlTab(page, "edge_types");
    const main = page.getByRole("main");
    const openTransaction = main.getByText("Open transaction", { exact: true });
    await runSql(
      page,
      "BEGIN; UPDATE edge_types SET label = 'budget-hold' WHERE id = 3",
      true,
    );
    await expect(openTransaction).toBeVisible();

    for (const other of ["customers", "orders", "wide_table"]) {
      await openWorkbenchSqlTab(page, other);
    }
    await expect(page.getByText(/to save resources/).first()).toBeVisible();
    await expect(
      page.getByText(/edge_types · SQL” to save resources/),
    ).toHaveCount(0);

    await activateWorkbenchTab(page, "edge_types");
    await expect(openTransaction).toBeVisible();
    await snap(page, "kept live past the budget");
    await runSql(page, "SELECT label FROM edge_types WHERE id = 3");
    await expectSingleValue(page, "budget-hold");
    await runSql(page, "ROLLBACK");
    await expect(openTransaction).toBeHidden();
  });

  test("the row limit stops a large read in read-only mode", async ({
    page,
  }) => {
    await openSqlTab(page, readOnlyPg, table);
    await runSql(
      page,
      "SELECT g, repeat('x', 2000) AS pad FROM generate_series(1, 3000000) g",
    );
    await expect(
      page.locator('[data-test="query-result-limited"]'),
    ).toBeVisible({ timeout: 10_000 });
  });

  test("cancel stops the query on the server", async ({ page }) => {
    await openSqlTab(page, writablePg, table);
    await runSql(page, "SELECT pg_sleep(30)");
    const cancel = page.getByRole("button", { name: "Cancel query" });
    await expect(cancel).toBeVisible();
    await cancel.click();
    await expect(page.getByRole("main").getByRole("alert")).toContainText(
      "query cancelled",
      { timeout: 5_000 },
    );
    await runSql(
      page,
      "SELECT count(*)::text FROM pg_stat_activity WHERE query = 'SELECT pg_sleep(30)' AND state = 'active'",
    );
    await expectSingleValue(page, "0");
  });

  test("the row limit stops the transfer and says so", async ({ page }) => {
    await openSqlTab(page, writablePg, table);
    await runSql(page, "SELECT g FROM generate_series(1, 1000000) g");
    await expect(
      page.locator('[data-test="query-result-limited"]'),
    ).toContainText("first 50 rows");
  });

  test("a writable read past the row limit shows its first rows while the rest is discarded", async ({
    page,
  }) => {
    await openSqlTab(page, writablePg, table);
    await runSql(
      page,
      "SELECT g, pg_sleep(0.0005) FROM generate_series(1, 12000) g",
    );
    const draining = page.locator('[data-test="query-draining"]');
    await expect(draining).toContainText("Showing 50 rows");
    await expect(draining).toContainText("discarding the rest");
    await expect(
      results(page).getByRole("cell", { name: "50", exact: true }),
    ).toBeVisible();
    await expect(
      page.getByRole("button", { name: "Cancel query" }),
    ).toBeVisible();
    await snap(page, "draining past the row limit");
    await expect(draining).toBeHidden({ timeout: 30_000 });
    await expect(
      page.locator('[data-test="query-result-limited"]'),
    ).toContainText("first 50 rows");
  });

  test("results keep exact values, types and NULL", async ({ page }) => {
    await openSqlTab(page, writablePg, table);
    await runSql(
      page,
      `SELECT id, exact, flag, span, uid, day, label FROM edge_types WHERE id = ${EXACT_ID}`,
    );
    const grid = results(page);
    for (const value of [
      EXACT_ID,
      "12345678901234567890.0123456789",
      "1 day 02:03:04",
      "a0eebc99-9c0b-4ef8-bb6d-6bb9bd380a11",
      "2026-01-01",
    ]) {
      await expect(
        grid.getByRole("cell", { name: value, exact: true }),
      ).toBeVisible();
    }
    await expect(grid.locator('[data-test="query-cell-null"]')).toHaveCount(1);
    await expect(
      page.locator('[data-test="query-column-type"]').first(),
    ).toHaveText("int8");
  });

  test("grid edits target the exact bigint row and keep NULL and dates", async ({
    page,
  }) => {
    await openConnection(page, writablePg);
    await openTreeItem(page, table);
    const grid = page.getByRole("main").getByRole("grid");
    const row = grid.getByRole("row").filter({ hasText: EXACT_ID });
    await expect(
      row.getByRole("gridcell", { name: "2026-01-01" }),
    ).toBeVisible();

    const flag = row.getByRole("gridcell").nth(4);
    await expect(flag).toHaveText("NULL");
    await flag.click();
    await page.getByRole("main").getByRole("heading").first().click();
    await expect(flag).toHaveText("NULL");
    await expect(page.getByText(/\d+ unsaved/)).toHaveCount(0);

    await row
      .getByRole("gridcell", { name: LABEL.trim(), exact: true })
      .dblclick();
    const input = row.getByRole("textbox");
    await input.fill("edited-exact");
    await input.press("Enter");
    const commit = page.getByRole("button", { name: "Commit" });
    if (await commit.isVisible().catch(() => false)) await commit.click();
    await expect(
      row.getByRole("gridcell", { name: "edited-exact" }),
    ).toBeVisible();

    await page.getByRole("main").getByRole("tab", { name: "SQL" }).click();
    await runSql(
      page,
      "SELECT id::text FROM edge_types WHERE label = 'edited-exact'",
    );
    await expectSingleValue(page, EXACT_ID);
    await runSql(
      page,
      `UPDATE edge_types SET label = '${LABEL}' WHERE id = ${EXACT_ID}`,
      true,
    );
    // A statement without a result set shows its summary, not a grid.
    await expect(
      page.locator('[data-test="query-result-summary"]'),
    ).toContainText("1 row updated");
  });
});

test.describe("exact inserts", () => {
  const table = ["Databases", "shop", "public", "edge_types"];
  const ID = "9007199254740995";
  const EXACT = "12345678901234567890.0123456789";

  test("the add-row dialog sends bigint and numeric values digit for digit", async ({
    page,
  }) => {
    await openConnection(page, writablePg);
    await openTreeItem(page, table);
    const main = page.getByRole("main");
    await main.getByRole("button", { name: "Add row" }).first().click();
    const dialog = page.getByRole("dialog", { name: "Add row" });
    await dialog.getByLabel("id", { exact: true }).fill(ID);
    await dialog.getByLabel("exact", { exact: true }).fill("12abc");
    await dialog.getByLabel("label", { exact: true }).fill("insert-exact");
    await dialog.getByRole("button", { name: "Add row" }).click();
    await expect(dialog.getByText("Must be a number.")).toBeVisible();
    await dialog.getByLabel("exact", { exact: true }).fill(EXACT);
    await dialog.getByRole("button", { name: "Add row" }).click();
    await expect(dialog).toBeHidden();
    const commit = page.getByRole("button", { name: "Commit" });
    if (await commit.isVisible().catch(() => false)) await commit.click();

    await main.getByRole("tab", { name: "SQL" }).click();
    await runSql(
      page,
      "SELECT id::text || '|' || exact::text FROM edge_types WHERE label = 'insert-exact'",
    );
    await expectSingleValue(page, `${ID}|${EXACT}`);
    await runSql(page, `DELETE FROM edge_types WHERE id = ${ID}`, true);
    await expect(
      page.locator('[data-test="query-result-summary"]'),
    ).toContainText("1 row deleted");
  });
});

test.describe("unsaved edits", () => {
  test("staged grid edits hold their tab like an open transaction", async ({
    page,
  }) => {
    const staged = uniqueName("live-pg-staged");
    await createConnection(page, "PostgreSQL", staged, {
      host: pg.host,
      port: pg.port,
      database: pg.database,
      username: pg.user,
      password: pg.password,
      read_only: { toggle: false },
    });
    await openConnection(page, staged);
    await openTreeItem(page, ["Databases", "shop", "public", "edge_types"]);
    const main = page.getByRole("main");
    const row = main
      .getByRole("grid")
      .getByRole("row")
      .filter({ hasText: EXACT_ID });
    await row
      .getByRole("gridcell", { name: LABEL.trim(), exact: true })
      .dblclick();
    const input = row.getByRole("textbox");
    await input.fill("staged-only");
    await input.press("Enter");
    await expect(page.getByText(/\d+ unsaved/)).toBeVisible();

    await openTreeItem(page, ["Databases", "shop", "public", "customers"]);
    await expect(
      main.getByRole("button", { name: /^Close .*edge_types/ }),
    ).toBeVisible();

    await main.getByRole("button", { name: /^Close .*edge_types/ }).click();
    const prompt = page.getByRole("alertdialog", { name: "Close this tab?" });
    await expect(prompt).toContainText("unsaved row changes");
    await snapCurrent(page, "staged edits close prompt");
    await prompt.getByRole("button", { name: "Keep open" }).click();
    await expect(
      main.getByRole("button", { name: /^Close .*edge_types/ }),
    ).toBeVisible();

    await main.getByRole("button", { name: /^Close .*edge_types/ }).click();
    await prompt.getByRole("button", { name: "Close tab" }).click();
    await expect(
      main.getByRole("button", { name: /^Close .*edge_types/ }),
    ).toHaveCount(0);
  });
});

test.describe("MySQL", () => {
  test("a database-scoped tab runs in its database", async ({ page }) => {
    await openConnection(page, writableMy);
    await openTreeItem(page, ["Databases", "shop", "edge_types"]);
    await page.getByRole("main").getByRole("tab", { name: "SQL" }).click();
    await runSql(page, "SELECT COUNT(*) AS n FROM edge_types");
    await expectSingleValue(page, "4");
    await runSql(page, "(SELECT 7 AS seven)");
    await expectSingleValue(page, "7");
    await runSql(
      page,
      "SELECT id, exact FROM edge_types ORDER BY id DESC LIMIT 1",
    );
    await expectSingleValue(page, "18446744073709551615");
    await expectSingleValue(page, "12345678901234567890.0123456789");
  });

  test("a procedure call shows every result set it returns", async ({
    page,
  }) => {
    await openConnection(page, writableMy);
    await openTreeItem(page, ["Databases", "shop", "edge_types"]);
    const main = page.getByRole("main");
    await main.getByRole("tab", { name: "SQL" }).click();
    await runSql(
      page,
      "CREATE PROCEDURE IF NOT EXISTS live_two_sets() BEGIN SELECT 'alpha' AS first_set; SELECT 'beta' AS second_set UNION ALL SELECT 'gamma'; END",
      true,
    );
    await expect(
      main.locator('[data-test="query-result-summary"]'),
    ).toContainText("CREATE");
    await runSql(page, "CALL live_two_sets()", true);
    const tabs = main.locator('[data-test="query-statement-tab"]');
    await expect(tabs).toHaveCount(2);
    await expect(tabs.nth(0)).toContainText("1 · set 1/2");
    await expect(tabs.nth(1)).toContainText("1 · set 2/2 · 2 rows");
    await tabs.nth(0).click();
    await expectSingleValue(page, "alpha");
    await tabs.nth(1).click();
    await expectSingleValue(page, "gamma");
    await snap(page, "mysql-call-result-sets");
  });
});
