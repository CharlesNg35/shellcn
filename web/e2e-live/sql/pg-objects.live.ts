import type { Locator, Page } from "@playwright/test";
import { docker, targetContainer } from "../docker";
import { fieldControl, uniqueName } from "../fixtures";
import { liveShot } from "../screens";
import {
  confirmTypedName,
  expandTree,
  expect,
  grid,
  main,
  openTreeItem,
  sqlClient,
  test,
} from "../smoke";

test.describe.configure({ mode: "serial" });

const schema = uniqueName("live_obj").replace(/-/g, "_");

function psql(sql: string): string {
  return docker(
    "exec",
    targetContainer("postgres"),
    ...sqlClient("postgres", sql),
  );
}

test.beforeAll(() => {
  psql(`
CREATE SCHEMA ${schema};
CREATE TABLE ${schema}.items (id int PRIMARY KEY, price int, touched int DEFAULT 0);
INSERT INTO ${schema}.items VALUES (1, 5), (2, 50);
CREATE FUNCTION ${schema}.touch() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN NEW.touched := NEW.touched + 1; RETURN NEW; END $$;
CREATE FUNCTION ${schema}.double(x int) RETURNS int LANGUAGE sql AS $$ SELECT x * 2 $$;
CREATE VIEW ${schema}.cheap AS SELECT id FROM ${schema}.items WHERE price < 10;`);
});

test.afterAll(() => {
  psql(
    `DROP SCHEMA IF EXISTS ${schema} CASCADE; DROP EXTENSION IF EXISTS hstore`,
  );
});

function row(page: Page, text: string): Locator {
  return grid(page).getByRole("row").filter({ hasText: text }).first();
}

async function pick(page: Page, control: Locator, option: string) {
  await control.click();
  await page.getByRole("option", { name: option, exact: true }).click();
}

async function selectRowAction(page: Page, text: string, action: string) {
  await row(page, text).getByRole("checkbox").check();
  await main(page).getByRole("button", { name: action }).click();
}

async function replaceEditorText(page: Page, text: string): Promise<Locator> {
  const editor = main(page).getByRole("textbox", { name: "Code editor" });
  await editor.click();
  await page.keyboard.press("ControlOrMeta+a");
  await page.keyboard.insertText(text);
  return editor;
}

test.describe("PostgreSQL database objects", () => {
  test("an extension installs into a schema from the database's Extensions tab and drops again", async ({
    page,
    connectLive,
  }) => {
    await connectLive("postgresql-writable");
    await expandTree(page, ["Databases"]);
    await openTreeItem(page, "shop");
    await main(page).getByRole("tab", { name: "Extensions" }).click();
    await expect(row(page, "plpgsql")).toBeVisible({ timeout: 20_000 });

    await main(page).getByRole("button", { name: "Install extension" }).click();
    const form = page.getByRole("dialog", { name: /^Install extension/ });
    await expect(form).toBeVisible();
    const name = await fieldControl(form, "name");
    await name.fill("hstore");
    await page.getByRole("option", { name: "hstore", exact: true }).click();
    const where = await fieldControl(form, "schema");
    await where.fill(schema);
    await page.getByRole("option", { name: schema, exact: true }).click();
    await expect(form.locator("label strong")).toHaveText("shop");
    await form.getByRole("textbox").last().fill("shop");
    await liveShot(page, "pg-extension-install-form");
    await form
      .getByRole("button", { name: "Install extension", exact: true })
      .click();
    await expect(form).toBeHidden({ timeout: 20_000 });
    expect(
      psql(
        `SELECT n.nspname FROM pg_extension x JOIN pg_namespace n ON n.oid = x.extnamespace WHERE x.extname = 'hstore'`,
      ),
    ).toContain(schema);

    await expect(row(page, "hstore")).toBeVisible();
    await liveShot(page, "pg-extensions-tab");
    const hoverNotInstalled = async () => {
      await row(page, "cube").locator("[data-bool]").hover();
      await expect(page.getByRole("tooltip")).toHaveText("Not installed");
    };
    await liveShot(page, "pg-extensions-installed-tooltip", hoverNotInstalled);
    await selectRowAction(page, "hstore", "Drop extension");
    const drop = page.getByRole("dialog", { name: /Drop extension/ });
    await expect(drop).toBeVisible();
    await liveShot(page, "pg-extension-drop-confirm");
    await drop
      .getByRole("button", { name: "Drop extension", exact: true })
      .click();
    await expect(drop).toBeHidden({ timeout: 20_000 });
    expect(
      psql(`SELECT count(*) FROM pg_extension WHERE extname = 'hstore'`),
    ).toMatch(/\b0\b/);
  });

  test("a trigger is created from the table's Triggers tab, fires, disables and drops", async ({
    page,
    connectLive,
  }) => {
    await connectLive("postgresql-writable");
    await expandTree(page, ["Databases", "shop", schema]);
    await openTreeItem(page, "items");
    await main(page).getByRole("tab", { name: "Triggers" }).click();
    await expect(main(page).getByText("No triggers.")).toBeVisible({
      timeout: 20_000,
    });

    await main(page).getByRole("button", { name: "Create trigger" }).click();
    const form = page.getByRole("dialog", { name: "Create trigger" });
    await (await fieldControl(form, "name")).fill("touch_price");
    await pick(page, await fieldControl(form, "timing"), "Before");
    await pick(
      page,
      form.locator('[data-field-path="events"] [data-pc-name="multiselect"]'),
      "Update",
    );
    await form
      .locator('[data-field-path="events"] [data-pc-section="dropdown"]')
      .click();
    await expect(page.getByRole("listbox")).toBeHidden();
    await pick(page, await fieldControl(form, "function"), `${schema}.touch`);
    await (
      await fieldControl(form, "when")
    ).fill("NEW.price IS DISTINCT FROM OLD.price");
    await expect(page.getByRole("listbox")).toHaveCount(0);
    await liveShot(page, "pg-trigger-create-form");
    await form
      .getByRole("button", { name: "Create trigger", exact: true })
      .click();
    await expect(form).toBeHidden({ timeout: 20_000 });
    await expect(row(page, "touch_price")).toContainText("BEFORE");
    await expect(row(page, "touch_price")).toContainText(`${schema}.touch`);
    await liveShot(page, "pg-triggers-tab");

    psql(`UPDATE ${schema}.items SET price = 6 WHERE id = 1`);
    expect(psql(`SELECT touched FROM ${schema}.items WHERE id = 1`)).toMatch(
      /\b1\b/,
    );

    await selectRowAction(page, "touch_price", "Disable");
    const disable = page.getByRole("dialog", { name: /Disable/ });
    await disable.getByRole("button", { name: "Disable", exact: true }).click();
    await expect(disable).toBeHidden({ timeout: 20_000 });
    psql(`UPDATE ${schema}.items SET price = 7 WHERE id = 1`);
    expect(psql(`SELECT touched FROM ${schema}.items WHERE id = 1`)).toMatch(
      /\b1\b/,
    );

    await selectRowAction(page, "touch_price", "Drop trigger");
    const drop = page.getByRole("dialog", { name: /Drop trigger/ });
    await drop
      .getByRole("button", { name: "Drop trigger", exact: true })
      .click();
    await expect(drop).toBeHidden({ timeout: 20_000 });
    await expect(main(page).getByText("No triggers.")).toBeVisible({
      timeout: 20_000,
    });
  });

  test("a view's definition is edited and saved in place, and the editor keeps to that view", async ({
    page,
    connectLive,
    issues,
  }) => {
    issues.allow(/status of 400 \(Bad Request\)/);
    await connectLive("postgresql-writable");
    await expandTree(page, ["Databases", "shop", schema]);
    await openTreeItem(page, "cheap");
    await main(page).getByRole("tab", { name: "Definition" }).click();
    const editor = main(page).getByRole("textbox", { name: "Code editor" });
    await expect(editor).toContainText(
      `CREATE OR REPLACE VIEW "${schema}"."cheap" AS`,
    );

    await replaceEditorText(
      page,
      `CREATE OR REPLACE VIEW "${schema}"."elsewhere" AS SELECT 1 AS id;`,
    );
    await main(page).getByRole("button", { name: "Save", exact: true }).click();
    await expect(main(page).getByRole("alert")).toContainText(
      "Keep the first line",
    );
    await liveShot(page, "pg-view-editor-other-view");

    await replaceEditorText(
      page,
      `CREATE OR REPLACE VIEW "${schema}"."cheap" AS\n SELECT id FROM ${schema}.items WHERE price < 100;`,
    );
    await main(page).getByRole("button", { name: "Save", exact: true }).click();
    await expect(page.getByText("Definition saved").first()).toBeVisible({
      timeout: 20_000,
    });
    expect(psql(`SELECT count(*) FROM ${schema}.cheap`)).toMatch(/\b2\b/);
    expect(
      psql(`SELECT to_regclass('${schema}.elsewhere') IS NULL AS gone`),
    ).toMatch(/\bt\b/);
    await liveShot(page, "pg-view-editor-saved");
  });

  test("a function's definition is edited and saved, and a new signature is refused", async ({
    page,
    connectLive,
    issues,
  }) => {
    issues.allow(/status of 400 \(Bad Request\)/);
    await connectLive("postgresql-writable");
    await expandTree(page, ["Databases", "shop"]);
    await openTreeItem(page, schema);
    await main(page).getByRole("tab", { name: "Functions" }).click();
    await row(page, "double").getByRole("gridcell").first().click();
    const editor = main(page).getByRole("textbox", { name: "Code editor" });
    await expect(editor).toContainText("CREATE OR REPLACE FUNCTION");

    await replaceEditorText(
      page,
      `CREATE OR REPLACE FUNCTION ${schema}.double(x bigint) RETURNS bigint LANGUAGE sql AS $$ SELECT x * 4 $$`,
    );
    await main(page).getByRole("button", { name: "Save", exact: true }).click();
    await confirmTypedName(page);
    await expect(main(page).getByRole("alert")).toContainText(
      "creates a new function",
    );
    await liveShot(page, "pg-function-editor-refused");
    expect(
      psql(
        `SELECT count(*) FROM pg_proc WHERE proname = 'double' AND pronamespace = '${schema}'::regnamespace`,
      ),
    ).toMatch(/\b1\b/);

    await replaceEditorText(
      page,
      `CREATE OR REPLACE FUNCTION ${schema}.double(x integer) RETURNS integer LANGUAGE sql AS $$ SELECT x * 3 $$`,
    );
    await main(page).getByRole("button", { name: "Save", exact: true }).click();
    await confirmTypedName(page);
    await expect(page.getByText("Definition saved").first()).toBeVisible({
      timeout: 20_000,
    });
    expect(psql(`SELECT ${schema}.double(2)`)).toMatch(/\b6\b/);
    await liveShot(page, "pg-function-editor-saved");
  });

  test("a read-only connection shows definitions read-only and offers no changes", async ({
    page,
    connectLive,
  }) => {
    await connectLive("postgresql");
    await expandTree(page, ["Databases", "shop", schema]);
    await openTreeItem(page, "cheap");
    await main(page).getByRole("tab", { name: "Definition" }).click();
    const editor = main(page).getByRole("textbox", { name: "Code editor" });
    await expect(editor).toContainText(
      `CREATE OR REPLACE VIEW "${schema}"."cheap" AS`,
    );
    await expect(editor).toHaveAttribute("contenteditable", "false");
    await expect(main(page).getByRole("button", { name: "Save" })).toHaveCount(
      0,
    );
    await liveShot(page, "pg-view-definition-read-only");

    await openTreeItem(page, "items");
    await main(page).getByRole("tab", { name: "Triggers" }).click();
    await expect(main(page).getByText("No triggers.")).toBeVisible({
      timeout: 20_000,
    });
    await expect(
      main(page).getByRole("button", { name: "Create trigger" }),
    ).toHaveCount(0);

    await openTreeItem(page, "shop");
    await main(page).getByRole("tab", { name: "Extensions" }).click();
    await expect(row(page, "plpgsql")).toBeVisible({ timeout: 20_000 });
    await expect(
      main(page).getByRole("button", { name: "Install extension" }),
    ).toHaveCount(0);
    await liveShot(page, "pg-extensions-read-only");
  });
});
