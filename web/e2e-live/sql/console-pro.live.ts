import type { Locator, Page } from "@playwright/test";
import { docker, targetContainer } from "../docker";
import { live } from "../env";
import { setTheme, snap, snapCurrent } from "../snap";
import { openSqlTab, sqlRunButton } from "../lifecycle-helpers";
import {
  createConnection,
  expect,
  openConnection,
  selectConnection,
  test,
  uniqueName,
} from "../fixtures";
import { expandTree } from "../smoke";

test.describe.configure({ mode: "serial" });

const pg = live.targets.postgres;
const name = uniqueName("live-console-pro");
const TABLE = "console_pro_tx";
const BIG = "console_pro_big";

function psql(sql: string): string {
  return docker(
    "exec",
    targetContainer("postgres"),
    "psql",
    "-U",
    pg.user,
    "-d",
    pg.database,
    "-tAc",
    sql,
  ).trim();
}

function main(page: Page) {
  return page.getByRole("main");
}

function editor(page: Page) {
  return main(page).getByRole("textbox", { name: "SQL editor" });
}

async function write(page: Page, text: string): Promise<void> {
  await editor(page).click({ position: { x: 8, y: 8 } });
  await page.keyboard.press("ControlOrMeta+a");
  await page.keyboard.press("Backspace");
  if (text) await page.keyboard.insertText(text);
  await page.keyboard.press("Escape");
}

async function run(page: Page, text: string, confirm = false): Promise<void> {
  await write(page, text);
  await sqlRunButton(page).click();
  if (confirm) {
    const dialog = page.getByRole("dialog", { name: "Confirm execution" });
    await dialog.getByRole("button", { name: "Run query" }).click();
    await expect(dialog).toBeHidden();
  }
}

async function open(page: Page): Promise<void> {
  await openConnection(page, name);
  await expandTree(page, ["Databases"]);
  await openSqlTab(page, "shop");
}

test.beforeAll(async ({ browser }) => {
  psql(`DROP TABLE IF EXISTS ${TABLE}; CREATE TABLE ${TABLE} (id int)`);
  const page = await browser.newPage();
  await createConnection(page, "PostgreSQL", name, {
    host: pg.host,
    port: pg.port,
    database: pg.database,
    username: pg.user,
    password: pg.password,
    read_only: { toggle: false },
  });
  await page.close();
});

test.afterAll(() => {
  psql(`DROP TABLE IF EXISTS ${TABLE}`);
});

test("completes columns with their types and shows a function's signature", async ({
  page,
}) => {
  await open(page);
  const popup = page.locator(".cm-tooltip-autocomplete");
  // A theme switch closes the popup, so each theme opens it again.
  for (const theme of ["light", "dark"] as const) {
    await setTheme(page, theme);
    await write(page, "SELECT  FROM customers");
    await editor(page).press("Home");
    for (let i = 0; i < 7; i++) await page.keyboard.press("ArrowRight");
    await page.keyboard.type("ema");
    await expect(popup).toBeVisible();
    await expect(popup.getByText("email", { exact: true })).toBeVisible();
    await expect(popup).toContainText(/text|character varying/);
    await snapCurrent(page, "completion-typed-columns");
    await page.keyboard.press("Escape");
  }
  await setTheme(page, "light");

  await write(page, "");
  await page.keyboard.type("SELECT left(");
  const signature = page.locator(".cm-shellcn-signature");
  await expect(signature).toBeVisible();
  await expect(signature).toContainText("left(");
  await expect(page.locator(".cm-shellcn-signature-active")).toHaveCount(1);
  await snap(page, "signature-help");
});

test("a schema past the completion cap completes a table's columns when it is typed", async ({
  page,
}) => {
  psql(`DROP SCHEMA IF EXISTS ${BIG} CASCADE; CREATE SCHEMA ${BIG};
DO $$ BEGIN FOR i IN 0..54 LOOP
  EXECUTE format('CREATE TABLE ${BIG}.t%s (%s)', lpad(i::text, 2, '0'),
    (SELECT string_agg('c' || g || ' int', ', ') FROM generate_series(0, 999) g));
END LOOP; END $$`);
  try {
    const asked: string[] = [];
    page.on("request", (request) => {
      const url = new URL(request.url());
      const relation = url.searchParams.get("p.relation");
      if (url.pathname.endsWith(".completion") && relation)
        asked.push(relation);
    });
    let catalogUrl = "";
    page.on("request", (request) => {
      const url = new URL(request.url());
      if (
        url.pathname.endsWith(".completion") &&
        !url.searchParams.has("p.relation")
      )
        catalogUrl = request.url();
    });
    await open(page);
    const popup = page.locator(".cm-tooltip-autocomplete");
    await expect.poll(() => catalogUrl).not.toBe("");
    const catalog = (await (await page.request.get(catalogUrl)).json()) as {
      items: { type?: string; parent?: string; label: string }[];
      columnsOnDemand?: boolean;
    };
    expect(
      {
        onDemand: catalog.columnsOnDemand,
        t54: catalog.items.filter((i) => i.label === "t54"),
        t54Columns: catalog.items.filter((i) => i.parent === `${BIG}.t54`)
          .length,
      },
      `${catalog.items.length} items`,
    ).toEqual({ onDemand: true, t54: [expect.anything()], t54Columns: 0 });
    for (const theme of ["light", "dark"] as const) {
      await setTheme(page, theme);
      // The catalog is large; completion is asked again until it is in place.
      await expect(async () => {
        await write(page, "");
        await page.keyboard.type("SELECT t54.c99");
        await expect(popup.getByText("c999", { exact: true })).toBeVisible({
          timeout: 2_000,
        });
      }).toPass();
      await expect(popup).toContainText("integer");
      await snapCurrent(page, "completion-columns-on-demand");
      await page.keyboard.press("Escape");
    }
    await setTheme(page, "light");
    expect(asked, "the left-out table's columns are asked for once").toEqual([
      `${BIG}.t54`,
    ]);
  } finally {
    psql(`DROP SCHEMA IF EXISTS ${BIG} CASCADE`);
  }
});

test("signing out forgets the completion catalog, so the next user loads it fresh", async ({
  browser,
  baseURL,
}) => {
  // Its own sign-in: signing out revokes the session, which the other tests share.
  const context = await browser.newContext({
    baseURL,
    storageState: { cookies: [], origins: [] },
  });
  const page = await context.newPage();
  const signIn = async () => {
    await page.locator("#login-username").fill(live.admin.username);
    await page
      .locator("input[type=password]")
      .first()
      .fill(live.admin.password);
    await page.keyboard.press("Enter");
    const remindLater = page.getByRole("button", { name: "Remind me later" });
    const filter = page.getByRole("searchbox", { name: "Filter connections" });
    await remindLater.or(filter).first().waitFor();
    if (await remindLater.isVisible()) await remindLater.click();
  };
  await page.goto("/");
  await signIn();
  const loads: string[] = [];
  page.on("request", (request) => {
    if (new URL(request.url()).pathname.endsWith(".completion"))
      loads.push(request.url());
  });
  const complete = async () => {
    await write(page, "SELECT  FROM customers");
    await editor(page).press("Home");
    for (let i = 0; i < 7; i++) await page.keyboard.press("ArrowRight");
    await page.keyboard.type("ema");
    const popup = page.locator(".cm-tooltip-autocomplete");
    await expect(popup.getByText("email", { exact: true })).toBeVisible();
    await page.keyboard.press("Escape");
  };

  await open(page);
  await complete();
  await expect.poll(() => loads.length).toBeGreaterThan(0);
  const first = loads.length;
  await complete();
  expect(loads.length, "a cached catalog is reused").toBe(first);

  // The page is never reloaded, so only sign-out can have emptied the cache.
  await page.evaluate(() => {
    (window as unknown as { sameDocument: boolean }).sameDocument = true;
  });
  await page.getByRole("button", { name: "Sign out" }).click();
  await expect(page.locator("#login-username")).toBeVisible();
  await signIn();
  await selectConnection(page, name, { goto: false });
  // Signing out ends the user's connection sessions, so it connects again.
  await main(page)
    .getByRole("button", { name: "Connect", exact: true })
    .click();
  await expandTree(page, ["Databases"]);
  await openSqlTab(page, "shop");
  expect(
    await page.evaluate(
      () => (window as unknown as { sameDocument?: boolean }).sameDocument,
    ),
  ).toBe(true);

  await complete();
  await expect
    .poll(() => loads.length, {
      message: "completion loads again after sign-out",
    })
    .toBeGreaterThan(first);
  await context.close();
});

test("marks a server error at its position with the message on hover", async ({
  page,
}) => {
  await open(page);
  await run(page, "SELECT 1;\nSELECT nope_column FROM customers;");
  const mark = main(page).locator(".cm-lintRange-error").first();
  await expect(mark).toBeVisible();
  await mark.hover();
  await expect(page.locator(".cm-tooltip-lint")).toContainText("nope_column");
  await snap(page, "server-error-diagnostic");
});

test("manual commit keeps changes until commit or rollback", async ({
  page,
}) => {
  await open(page);
  const mode = main(page).getByRole("combobox", { name: "Transaction mode" });
  await mode.click();
  await page.getByRole("option", { name: "Manual commit" }).click();

  await run(page, `INSERT INTO ${TABLE} VALUES (1)`, true);
  const controls = main(page).locator(
    '[data-test="query-transaction-controls"]',
  );
  await expect(controls).toBeVisible();
  expect(psql(`SELECT count(*) FROM ${TABLE}`)).toBe("0");
  // The transaction segment never runs into the icon actions.
  const segment = (await controls.boundingBox())!;
  const history = (await main(page)
    .locator('[data-test="query-history-button"]')
    .boundingBox())!;
  expect(segment.x + segment.width).toBeLessThanOrEqual(history.x);
  await snap(page, "manual-commit-open-transaction");
  // At 1024 the panel is about 500px wide: the toolbar stays one row and the
  // icon actions fold into the overflow menu.
  await page.setViewportSize({ width: 1024, height: 768 });
  const toolbar = main(page).locator('[data-test="query-toolbar"]');
  const runButton = sqlRunButton(page);
  // Vertical centre, so controls of different heights on one row compare equal.
  const rowOf = async (el: Locator) => {
    const box = (await el.boundingBox())!;
    return Math.round(box.y + box.height / 2);
  };
  await expect
    .poll(async () =>
      Math.abs((await rowOf(controls)) - (await rowOf(runButton))),
    )
    .toBeLessThan(6);
  expect(
    await rowOf(main(page).getByRole("combobox", { name: "Database" })),
  ).toBe(await rowOf(main(page).getByRole("combobox", { name: "Schema" })));
  await expect(
    toolbar.getByRole("button", { name: "More actions" }),
  ).toBeVisible();
  await snap(page, "manual-commit-open-transaction-1024");
  await toolbar.getByRole("button", { name: "More actions" }).click();
  await expect(
    page.getByRole("menuitem", { name: "Save query" }),
  ).toBeVisible();
  await snapCurrent(page, "toolbar-overflow-menu-1024");
  await page.keyboard.press("Escape");
  // The icon-only Commit names itself on keyboard focus.
  await controls.getByRole("button", { name: "Roll back" }).focus();
  await page.keyboard.press("Shift+Tab");
  await expect(controls.getByRole("button", { name: "Commit" })).toBeFocused();
  await expect(page.getByRole("tooltip")).toHaveText("Commit the transaction");
  await snapCurrent(page, "commit-tooltip-on-focus-1024");
  await page.setViewportSize({ width: 1440, height: 900 });
  await controls.getByRole("button", { name: "Roll back" }).click();
  await expect(controls).toBeHidden();
  expect(psql(`SELECT count(*) FROM ${TABLE}`)).toBe("0");

  await run(page, `INSERT INTO ${TABLE} VALUES (2)`, true);
  await expect(controls).toBeVisible();
  await controls.getByRole("button", { name: "Commit" }).click();
  await expect(controls).toBeHidden();
  expect(psql(`SELECT count(*) FROM ${TABLE}`)).toBe("1");
});

test("shows a result as JSON with folding", async ({ page }) => {
  await open(page);
  await run(
    page,
    "SELECT 1 AS id, json_build_object('a', 1, 'b', json_build_array(1, 2)) AS doc",
  );
  const views = main(page).locator('[data-test="query-result-view"]');
  await views.getByRole("button", { name: "JSON view" }).click();
  const json = main(page).locator('[data-test="query-result-json"]');
  await expect(json).toContainText('"doc"');
  await expect(json.locator(".cm-foldGutter")).toBeVisible();
  await snap(page, "result-json-view");
  await page.setViewportSize({ width: 1024, height: 768 });
  await snap(page, "result-json-view-1024");
  await page.setViewportSize({ width: 1440, height: 900 });
  await views.getByRole("button", { name: "Grid view" }).click();
  await expect(json).toBeHidden();
});
