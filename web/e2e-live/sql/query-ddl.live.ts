import type { Locator, Page } from "@playwright/test";
import { live } from "../env";
import { snap } from "../snap";
import {
  createConnection,
  expect,
  openConnection,
  test,
  uniqueName,
} from "../fixtures";

test.describe.configure({ mode: "serial" });

const pg = live.targets.postgres;
const my = live.targets.mysql;
const pgName = uniqueName("live-pg-ddl");
const myName = uniqueName("live-my-ddl");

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

async function openDDL(page: Page, path: string[]): Promise<Locator> {
  await openTreeItem(page, path);
  const main = page.getByRole("main");
  await main.getByRole("tab", { name: "DDL" }).click();
  const code = main.getByRole("textbox", { name: "Document text" });
  await expect(code).toBeVisible();
  return code;
}

async function expectHighlightedSql(code: Locator): Promise<void> {
  await expect(code).toContainText("CREATE TABLE");
  await expect(code).not.toContainText("\\n");
  await expect(code).not.toContainText('"definition"');
  // Keywords are coloured by the SQL grammar, so they sit in their own spans.
  await expect(
    code.locator("span", { hasText: /^CREATE$/ }).first(),
  ).toBeVisible();
}

test.beforeAll(async ({ browser }) => {
  const page = await browser.newPage();
  await createConnection(page, "PostgreSQL", pgName, {
    host: pg.host,
    port: pg.port,
    database: pg.database,
    username: pg.user,
    password: pg.password,
  });
  await createConnection(page, "MySQL / MariaDB", myName, {
    host: my.host,
    port: my.port,
    database: "mysql",
    username: my.user,
    password: my.password,
  });
  await page.close();
});

test("PostgreSQL DDL is complete, highlighted SQL", async ({ page }) => {
  await openConnection(page, pgName);
  const customers = await openDDL(page, [
    "Databases",
    "shop",
    "public",
    "customers",
  ]);
  await expectHighlightedSql(customers);
  await expect(customers).toContainText('CREATE TABLE "public"."customers"');
  await expect(customers).toContainText('"id" bigserial NOT NULL');
  await expect(customers).toContainText("PRIMARY KEY (id)");
  await expect(customers).toContainText(
    'CONSTRAINT "customers_email_key" UNIQUE (email)',
  );
  await snap(page, "query-ddl-postgresql-customers");

  const orders = await openDDL(page, ["Databases", "shop", "public", "orders"]);
  await expect(orders).toContainText(
    "FOREIGN KEY (customer_id) REFERENCES customers(id)",
  );
  await expect(orders).toContainText(
    "CREATE INDEX orders_customer_idx ON public.orders USING btree (customer_id);",
  );
});

test("Ctrl+F opens search inside a DDL document", async ({ page }) => {
  await openConnection(page, pgName);
  const code = await openDDL(page, [
    "Databases",
    "shop",
    "public",
    "customers",
  ]);
  await code.click();
  await page.keyboard.press("ControlOrMeta+f");
  const search = page.getByRole("main").locator(".cm-search");
  await expect(search).toBeVisible();
  // The search field commits its query on keyup, so type it key by key.
  await page.keyboard.type("UNIQUE");
  await expect(
    page.getByRole("main").locator(".cm-searchMatch").first(),
  ).toBeVisible();
  await snap(page, "query-ddl-search");
  // Taking the snapshots toggles the theme, which moves focus away.
  await search.getByRole("textbox").first().focus();
  await page.keyboard.press("Escape");
  await expect(search).toBeHidden();

  await page.getByRole("main").getByRole("button", { name: "Find" }).click();
  await expect(search).toBeVisible();
});

test("MySQL DDL comes from SHOW CREATE TABLE", async ({ page }) => {
  await openConnection(page, myName);
  const code = await openDDL(page, ["Databases", "shop", "customers"]);
  await expectHighlightedSql(code);
  await expect(code).toContainText("CREATE TABLE `customers`");
  await expect(code).toContainText("PRIMARY KEY (`id`)");
  await expect(code).toContainText("UNIQUE KEY `email`");
  await snap(page, "query-ddl-mysql-customers");
});
