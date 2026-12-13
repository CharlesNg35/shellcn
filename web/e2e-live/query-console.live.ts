import { resolve } from "node:path";
import { DatabaseSync } from "node:sqlite";
import type { Locator, Page } from "@playwright/test";
import { live } from "./env";
import { snap, snapCurrent } from "./snap";
import { startPerf } from "./perf";
import {
  createConnection,
  expect,
  openConnection,
  test,
  uniqueName,
} from "./fixtures";

test.describe.configure({ mode: "serial" });

const pg = live.targets.postgres;
const my = live.targets.mysql;
const mongo = live.targets.mongo;
const pgName = uniqueName("live-pg-console");
const myName = uniqueName("live-my-console");
const mongoName = uniqueName("live-mongo-console");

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

function main(page: Page): Locator {
  return page.getByRole("main");
}

function editor(page: Page, name = "SQL editor"): Locator {
  return main(page).getByRole("textbox", { name });
}

function runButton(page: Page, name = "Run query"): Locator {
  return main(page).getByRole("button", { name, exact: true });
}

async function openConsole(
  page: Page,
  connection: string,
  path: string[],
  tab = "SQL",
  editorName = "SQL editor",
): Promise<void> {
  await openConnection(page, connection);
  await openTreeItem(page, path);
  await main(page).getByRole("tab", { name: tab, exact: true }).click();
  await expect(editor(page, editorName)).toBeVisible();
  await expect(
    runButton(page, editorName === "SQL editor" ? "Run query" : "Run"),
  ).toBeEnabled();
}

async function write(page: Page, text: string, name = "SQL editor") {
  await editor(page, name).click();
  await page.keyboard.press("ControlOrMeta+a");
  await page.keyboard.insertText(text);
  await page.keyboard.press("Escape");
}

function statementTabs(page: Page): Locator {
  return main(page).locator('[data-test="query-statement-tab"]');
}

function grid(page: Page): Locator {
  return main(page).getByRole("table").last();
}

test.beforeAll(async ({ browser }) => {
  const page = await browser.newPage();
  await createConnection(page, "PostgreSQL", pgName, {
    host: pg.host,
    port: pg.port,
    database: pg.database,
    username: pg.user,
    password: pg.password,
    read_only: { toggle: false },
    row_limit: 500,
  });
  await createConnection(page, "MySQL / MariaDB", myName, {
    host: my.host,
    port: my.port,
    database: "shop",
    username: my.user,
    password: my.password,
  });
  await createConnection(page, "MongoDB", mongoName, {
    host: mongo.host,
    port: mongo.port,
    database: mongo.database,
    username: mongo.user,
    password: mongo.password,
  });
  await page.close();
});

test.describe("PostgreSQL console", () => {
  const shop = ["Databases", "shop"];

  test("Ctrl+Enter runs the statement at the cursor, Shift+Ctrl+Enter runs all", async ({
    page,
  }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await openConsole(page, pgName, shop);
    await expect(runButton(page)).toHaveAttribute(
      "title",
      /(Ctrl\+Enter|⌘↵) runs the statement at the cursor/,
    );
    await write(
      page,
      "SELECT 1 AS first_col;\nSELECT 2 AS second_col;\nSELECT 3 AS third_col;",
    );
    await page.keyboard.press("ControlOrMeta+Home");
    await page.keyboard.press("ArrowDown");
    await page.keyboard.press("ControlOrMeta+Enter");
    await expect(
      grid(page).getByRole("columnheader", { name: /second_col/ }),
    ).toBeVisible();
    await expect(statementTabs(page)).toHaveCount(0);
    await expect(main(page).locator(".cm-shellcn-executed-mark")).toHaveText(
      "SELECT 2 AS second_col",
    );

    await page.keyboard.press("ControlOrMeta+Shift+Enter");
    await expect(statementTabs(page)).toHaveCount(3);
    await expect(statementTabs(page).last()).toContainText("1 row");
    await expect(
      grid(page).getByRole("columnheader", { name: /third_col/ }),
    ).toBeVisible();
    await statementTabs(page).first().click();
    await expect(
      grid(page).getByRole("columnheader", { name: /first_col/ }),
    ).toBeVisible();
    await snap(page, "run-all-1280");
  });

  test("each statement gets a tab with affected rows and timing", async ({
    page,
  }) => {
    await page.setViewportSize({ width: 1920, height: 1080 });
    await openConsole(page, pgName, shop);
    await write(
      page,
      [
        "CREATE TEMP TABLE live_console (id int, label text);",
        "INSERT INTO live_console VALUES (1, 'a'), (2, 'b'), (3, 'c');",
        "UPDATE live_console SET label = 'z' WHERE id > 1;",
        "SELECT * FROM live_console ORDER BY id;",
      ].join("\n"),
    );
    await page.keyboard.press("ControlOrMeta+Shift+Enter");
    const confirm = page.getByRole("dialog", { name: "Confirm execution" });
    await confirm.getByRole("button", { name: "Run query" }).click();
    await expect(confirm).toBeHidden();
    await expect(statementTabs(page)).toHaveCount(4);
    await expect(statementTabs(page).nth(1)).toContainText("3 rows inserted");
    await expect(statementTabs(page).nth(2)).toContainText("2 rows updated");
    await expect(statementTabs(page).nth(3)).toContainText(/\d+(\.\d+)? ?m?s/);
    await expect(grid(page).locator("tbody tr")).toHaveCount(3);
    await snap(page, "statement-tabs-1920");
  });

  test("an error clears the stale result, shows the cause and marks the editor", async ({
    page,
  }) => {
    await page.setViewportSize({ width: 1024, height: 768 });
    await openConsole(page, pgName, shop);
    await write(page, "SELECT 1 AS ok;");
    await page.keyboard.press("ControlOrMeta+Enter");
    await expect(grid(page).locator("tbody tr")).toHaveCount(1);

    await write(page, "SELECT 1 AS ok;\nSELECT missing_col FROM customers;");
    await page.keyboard.press("ControlOrMeta+End");
    await page.keyboard.press("ControlOrMeta+Enter");
    const pane = main(page).locator('[data-test="query-error-pane"]');
    await expect(pane).toBeVisible();
    await expect(pane.locator('[data-test="query-error-message"]')).toHaveText(
      /column "missing_col" does not exist/,
    );
    await expect(pane).not.toContainText("unavailable:");
    await expect(pane).toContainText("42703");
    await expect(main(page).locator("tbody")).toHaveCount(0);
    await expect(main(page).locator(".cm-shellcn-error-mark")).toHaveText(
      "missing_col",
    );
    const box = await pane.boundingBox();
    expect(box!.width).toBeLessThanOrEqual(1024);
    await snap(page, "error-pane-1024");

    await pane.getByRole("button", { name: /Show in editor/ }).click();
    await expect(editor(page)).toBeFocused();
  });

  test("history survives a reload and is searchable", async ({ page }) => {
    const marker = `hist_${Date.now().toString(36)}`;
    await openConsole(page, pgName, shop);
    await write(page, `SELECT '${marker}' AS marker;`);
    await page.keyboard.press("ControlOrMeta+Enter");
    await expect(grid(page)).toContainText(marker);

    await page.reload();
    await openConsole(page, pgName, shop);
    await editor(page).click();
    await page.keyboard.press("ControlOrMeta+h");
    const drawer = page.getByRole("dialog", { name: "Queries" });
    await expect(drawer).toBeVisible();
    await drawer
      .getByRole("searchbox", { name: "Search queries" })
      .fill(marker);
    const item = drawer.locator('[data-test="query-history-item"]');
    await expect(item).toHaveCount(1);
    await expect(item).toContainText(marker);
    await snapCurrent(page, "history-drawer");
    await item.locator('[data-pc-section="nodetogglebutton"]').first().click();
    await expect(editor(page)).toContainText(marker);
  });

  test("saves a query by name and finds it in Saved", async ({ page }) => {
    const name = `saved ${Date.now().toString(36)}`;
    await openConsole(page, pgName, shop);
    await write(page, "SELECT count(*) FROM customers;");
    await main(page).getByRole("button", { name: "Save query" }).click();
    const dialog = page.getByRole("dialog", { name: /Save query/ });
    await dialog.getByRole("textbox").fill(name);
    await dialog.getByRole("button", { name: "Save", exact: true }).click();
    await expect(dialog).toBeHidden();
    await main(page)
      .getByRole("button", { name: /History and saved queries/ })
      .click();
    const drawer = page.getByRole("dialog", { name: "Queries" });
    await drawer.getByRole("tab", { name: /Saved/ }).click();
    await expect(
      drawer.locator('[data-test="query-saved-item"]', { hasText: name }),
    ).toBeVisible();
  });

  test("formats SQL and explains it as a plan tree", async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await openConsole(page, pgName, shop);
    await write(
      page,
      "select c.id, count(*) from customers c join customers d on d.id = c.id group by c.id order by 2 desc",
    );
    await main(page)
      .getByRole("button", { name: /Format query/ })
      .click();
    await expect(editor(page).locator(".cm-line")).not.toHaveCount(1);

    await main(page).getByRole("button", { name: "Explain" }).click();
    const plan = main(page).locator('[data-test="query-plan"]');
    await expect(plan).toBeVisible();
    await expect(
      plan.locator('[data-test="query-plan-node"]').first(),
    ).toBeVisible();
    expect(
      await plan.locator('[data-test="query-plan-node"]').count(),
    ).toBeGreaterThan(1);
    await expect(plan).toContainText(/Scan/);
    await snap(page, "explain-plan");

    await main(page).getByRole("button", { name: "More run options" }).click();
    await page.getByRole("menuitem", { name: /Explain analyze/ }).click();
    await expect(plan).toContainText(/Execution|Actual|time/i);
  });

  test("switches database and schema from the console pickers", async ({
    page,
  }) => {
    await openConsole(page, pgName, ["Databases"]);
    const database = main(page).locator('[data-test="query-control-database"]');
    await database.click();
    await page.getByRole("option", { name: "shop", exact: true }).click();
    await expect(runButton(page)).toBeEnabled();
    await write(
      page,
      "SELECT current_database() AS db, current_schema() AS s;",
    );
    await page.keyboard.press("ControlOrMeta+Enter");
    await expect(grid(page).getByRole("cell", { name: "shop" })).toBeVisible();
    await snap(page, "context-pickers");
  });

  test("keeps a 10k-row read responsive", async ({ page }) => {
    await openConsole(page, pgName, shop);
    await write(
      page,
      "SELECT g AS id, md5(g::text) AS hash, now() AS at FROM generate_series(1, 10000) g;",
    );
    const stop = await startPerf(page);
    const started = Date.now();
    await page.keyboard.press("ControlOrMeta+Enter");
    await expect(
      main(page).locator('[data-test="query-result-limited"]'),
    ).toBeVisible({
      timeout: 15_000,
    });
    const elapsed = Date.now() - started;
    await expect(
      grid(page).getByRole("cell", { name: "1", exact: true }),
    ).toBeVisible();
    const runReport = await stop();
    const stopScroll = await startPerf(page);
    await grid(page).hover();
    for (let i = 0; i < 20; i += 1) {
      await page.mouse.wheel(0, 600);
      await page.waitForTimeout(50);
    }
    await expect(
      grid(page).getByRole("cell", { name: "500", exact: true }),
    ).toBeVisible();
    const scrollReport = await stopScroll();
    const perf = { elapsed, run: runReport, scroll: scrollReport };
    test
      .info()
      .annotations.push({ type: "perf", description: JSON.stringify(perf) });
    console.log(`query-console perf ${JSON.stringify(perf)}`);
    expect(runReport.blockingMs).toBeLessThan(500);
    expect(scrollReport.blockingMs).toBeLessThan(500);
  });

  test("works from the keyboard alone", async ({ page }) => {
    await openConsole(page, pgName, shop);
    await editor(page).focus();
    await page.keyboard.press("ControlOrMeta+a");
    await page.keyboard.type("SELECT 42 AS answer");
    await page.keyboard.press("Escape");
    await page.keyboard.press("ControlOrMeta+Enter");
    await expect(grid(page).getByRole("cell", { name: "42" })).toBeVisible();
    await page.keyboard.press("ControlOrMeta+h");
    const drawer = page.getByRole("dialog", { name: "Queries" });
    await expect(drawer).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(drawer).toBeHidden();
    const resizer = main(page).locator('[data-test="query-editor-resizer"]');
    await resizer.focus();
    const before = Number(await resizer.getAttribute("aria-valuenow"));
    await page.keyboard.press("ArrowDown");
    await expect(resizer).not.toHaveAttribute("aria-valuenow", String(before));
  });
});

test.describe("MySQL console", () => {
  test("runs at the cursor and explains as a tree", async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await openConsole(page, myName, ["Databases", "shop"]);
    await write(page, "SELECT 1 AS a;\nSELECT 2 AS b;");
    await page.keyboard.press("ControlOrMeta+End");
    await page.keyboard.press("ControlOrMeta+Enter");
    await expect(
      grid(page).getByRole("columnheader", { name: /^b/ }),
    ).toBeVisible();

    await write(page, "SELECT 1 AS a;\nSELECT 2 FROM WHERE;");
    await page.keyboard.press("ControlOrMeta+End");
    await page.keyboard.press("ControlOrMeta+Enter");
    const pane = main(page).locator('[data-test="query-error-pane"]');
    await expect(pane).toContainText("You have an error in your SQL syntax");
    await expect(
      main(page)
        .locator(".cm-shellcn-error-mark, .cm-shellcn-error-line")
        .first(),
    ).toBeVisible();

    await write(page, "SELECT * FROM customers WHERE id > 1 ORDER BY id");
    await main(page).getByRole("button", { name: "Explain" }).click();
    const plan = main(page).locator('[data-test="query-plan"]');
    await expect(
      plan.locator('[data-test="query-plan-node"]').first(),
    ).toBeVisible();
    await snap(page, "mysql-plan");
  });
});

test.describe("MongoDB shell", () => {
  test("runs mongosh statements at the cursor", async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await openConsole(
      page,
      mongoName,
      ["Databases", "shop"],
      "Console",
      "MongoDB shell editor",
    );
    await write(
      page,
      "db.edge_types.countDocuments({});\ndb.edge_types.find({}).sort({ _id: 1 }).limit(2)",
      "MongoDB shell editor",
    );
    await page.keyboard.press("ControlOrMeta+End");
    await page.keyboard.press("ControlOrMeta+Enter");
    await expect(grid(page).locator("tbody tr")).toHaveCount(2);

    await write(
      page,
      "db.edge_types.find({ a: nope })",
      "MongoDB shell editor",
    );
    await page.keyboard.press("ControlOrMeta+Enter");
    const pane = main(page).locator('[data-test="query-error-pane"]');
    await expect(pane).toBeVisible();
    await expect(pane).not.toContainText("invalid input:");
    await snap(page, "mongo-shell");
  });

  // Regression: a deeply nested literal once overflowed the server's stack
  // and took the whole process down. The connection is read-only (the
  // default), so any user with access could do it.
  test("refuses deep nesting, oversized messages and server-side JS without falling over", async ({
    page,
  }) => {
    test.setTimeout(180_000);
    await openConsole(
      page,
      mongoName,
      ["Databases", "shop"],
      "Console",
      "MongoDB shell editor",
    );
    const pane = main(page).locator('[data-test="query-error-pane"]');
    // A multi-megabyte line wraps far past the viewport, so the editor is
    // focused rather than clicked.
    const replace = async (text: string) => {
      await editor(page, "MongoDB shell editor").focus();
      await page.keyboard.press("ControlOrMeta+a");
      await page.keyboard.insertText(text);
    };
    const alive = async () => {
      await replace("db.edge_types.countDocuments({})");
      await page.keyboard.press("ControlOrMeta+Enter");
      // countDocuments answers with the command's n and ok fields.
      await expect(grid(page).locator("tbody tr")).toHaveCount(2);
      await expect(pane).toBeHidden();
    };

    await replace(`db.x.find({ a: ${"[".repeat(2_000_000)} })`);
    await page.keyboard.press("ControlOrMeta+Enter");
    await expect(pane).toContainText("nest deeper than 100 levels", {
      timeout: 60_000,
    });
    await alive();

    await replace('db.edge_types.find({ $where: "sleep(100) || true" })');
    await page.keyboard.press("ControlOrMeta+Enter");
    await expect(pane).toContainText("server-side JavaScript");

    await replace(`db.x.find({ a: "${"x".repeat(5 * 1024 * 1024)}" })`);
    await page.keyboard.press("ControlOrMeta+Enter");
    await expect(pane).toContainText("connection to the database was lost", {
      timeout: 60_000,
    });
    const reconnect = main(page).getByRole("button", { name: "Reconnect" });
    if (await reconnect.isVisible()) await reconnect.click();
    await expect(runButton(page, "Run")).toBeEnabled({ timeout: 30_000 });
    await alive();
  });
});

// Reads the slot's own control-plane database, read-only, so the check sees
// rows the API no longer exposes.
function connectionRows(connectionId: string): Record<string, number> {
  const db = new DatabaseSync(resolve(live.stateDir, "data/shellcn.db"), {
    readOnly: true,
  });
  try {
    const counts: Record<string, number> = {};
    for (const table of [
      "query_history_entries",
      "saved_queries",
      "ai_conversations",
      "plugin_storage_items",
      "grants",
      "connection_placements",
    ]) {
      const row = db
        .prepare(`SELECT COUNT(*) AS n FROM ${table} WHERE connection_id = ?`)
        .get(connectionId) as { n: number };
      counts[table] = Number(row.n);
    }
    return counts;
  } finally {
    db.close();
  }
}

test.describe("Deleting a console connection", () => {
  test("removes its query history and every other connection-scoped row", async ({
    page,
  }) => {
    await openConnection(page, mongoName);
    const id = new URL(page.url()).pathname.split("/c/")[1]?.split("/")[0];
    expect(id).toBeTruthy();
    expect(connectionRows(id!).query_history_entries).toBeGreaterThan(0);

    await main(page).getByRole("button", { name: "Delete connection" }).click();
    await page
      .getByRole("alertdialog")
      .getByRole("button", { name: "Delete", exact: true })
      .click();
    await expect(page.getByText("Connection deleted")).toBeVisible();

    await expect
      .poll(() => Object.values(connectionRows(id!)).every((n) => n === 0))
      .toBe(true);
  });
});
