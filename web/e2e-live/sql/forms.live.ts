import {
  createConnection,
  fieldControl,
  openConnection,
  uniqueName,
} from "../fixtures";
import { connectionSpecs } from "../connections";
import { docker, targetContainer } from "../docker";
import { pluginManifest } from "../manifest";
import { liveShot } from "../screens";
import { snapCurrent } from "../snap";
import {
  expandTree,
  expect,
  main,
  openTreeItem,
  sqlClient,
  test,
} from "../smoke";

test("postgresql table form validates nested columns and drop needs the typed name, in the UI and at the gateway", async ({
  page,
  sqlTables,
}) => {
  const manifest = await pluginManifest(page.request, "postgresql");
  const name = uniqueName("forms-pg");
  await createConnection(page, manifest.title, name, {
    ...connectionSpecs.postgresql.fields(),
    read_only: { toggle: false },
  });
  await openConnection(page, name);
  await expect(
    main(page).getByRole("button", { name: "Disconnect" }),
  ).toBeVisible({ timeout: 30_000 });
  await expandTree(page, ["Databases", "shop"]);
  await openTreeItem(page, "public");
  await main(page).getByRole("tab", { name: "Tables" }).click();

  await main(page).getByRole("button", { name: "Create table" }).click();
  const form = page.getByRole("dialog", { name: /Create table/ });
  await expect(form).toBeVisible();
  const table = uniqueName("forms_tbl").replace(/-/g, "_");
  sqlTables("postgres", table);
  await (await fieldControl(form, "name")).fill(table);

  await form.getByRole("button", { name: "Create table", exact: true }).click();
  await expect(form.locator('[aria-invalid="true"]').first()).toBeVisible();
  await expect(form.locator('[aria-invalid="true"]').first()).toBeFocused();

  const nameControl = await fieldControl(form, "columns[0].name");
  await nameControl.fill(" id");
  await form.getByRole("button", { name: "Create table", exact: true }).click();
  await expect(nameControl).toHaveAttribute("aria-invalid", "true");
  await expect(
    form
      .locator('[data-field-path="columns[0].name"]')
      .getByText(/^Names cannot start or end with a space/),
  ).toBeVisible();
  await nameControl.fill("id");
  const typeControl = await fieldControl(form, "columns[0].type");
  await typeControl.pressSequentially("int");
  await page.getByRole("option", { name: "integer", exact: true }).click();

  // Column order is the table's order: rows move with Alt+Arrow or their row
  // actions, focus stays with the moved row, and the result reaches Postgres.
  const add = form.getByRole("button", { name: /^Add column$/i });
  for (const [i, col] of ["email", "created"].entries()) {
    await add.click();
    await (await fieldControl(form, `columns[${i + 1}].name`)).fill(col);
    const type = await fieldControl(form, `columns[${i + 1}].type`);
    await type.pressSequentially("tex");
    await page.getByRole("option", { name: "text", exact: true }).click();
  }
  const email = form.getByRole("textbox", {
    name: "Name, column 2",
    exact: true,
  });
  await email.focus();
  await page.keyboard.press("Alt+ArrowUp");
  const moved = form.getByRole("textbox", {
    name: "Name, column 1",
    exact: true,
  });
  await expect(moved).toHaveValue("email");
  await expect(moved).toBeFocused();
  await expect(
    form.getByText("email moved to position 1 of 3."),
  ).toBeAttached();
  await form.getByRole("button", { name: "Move Column 3 up" }).click();
  await expect(
    form.getByRole("textbox", { name: "Name, column 2", exact: true }),
  ).toHaveValue("created");
  await expect(
    form.getByRole("button", { name: "Move Column 2 up" }),
  ).toBeFocused();
  await liveShot(page, "pg-create-table-reordered");
  await form.getByRole("button", { name: "Create table", exact: true }).click();
  await expect(form).toBeHidden({ timeout: 20_000 });
  const order = docker(
    "exec",
    targetContainer("postgres"),
    ...sqlClient(
      "postgres",
      `SELECT string_agg(column_name, '|' ORDER BY ordinal_position) AS cols FROM information_schema.columns WHERE table_name = '${table}'`,
    ),
  );
  expect(order).toContain("email|created|id");

  const row = main(page).getByRole("row").filter({ hasText: table }).first();
  await expect(row).toBeVisible({ timeout: 20_000 });
  await row.click();
  await main(page).getByRole("button", { name: "Danger zone" }).first().click();
  // The UI computes no phrase: choosing the action sends the call without
  // one, the gateway holds it (428) and names the phrase, and only that
  // phrase runs it.
  const sent: string[] = [];
  await page.route("**/x/postgresql.table.drop**", async (route) => {
    sent.push(route.request().headers()["x-shellcn-confirm"] ?? "");
    await route.continue();
  });
  const held = page.waitForResponse((r) =>
    r.url().includes("/x/postgresql.table.drop"),
  );
  await page.getByRole("menuitem", { name: "Drop table" }).click();
  expect((await held).status()).toBe(428);

  const confirm = page.getByRole("dialog").filter({ hasText: table }).last();
  await expect(confirm).toBeVisible();
  const drop = confirm.getByRole("button", { name: /^Drop/ });
  const typed = confirm.getByRole("textbox").last();
  await expect(typed).toBeFocused();
  await expect(confirm.locator("label strong")).toHaveText(table);
  await expect(confirm.locator('p[id$="-context"]')).toContainText(
    new RegExp(`schema\\s*public.*table\\s*${table}`),
  );
  await expect(drop).toBeDisabled();
  await page.keyboard.press("Enter");
  await expect(confirm).toBeVisible();
  await typed.fill(table.slice(0, -1));
  await expect(drop).toBeDisabled();
  await typed.fill(table);
  await expect(drop).toBeEnabled();
  await snapCurrent(page, "sql-drop-held-confirm");
  const dropped = page.waitForResponse((r) =>
    r.url().includes("/x/postgresql.table.drop"),
  );
  await drop.click();
  expect((await dropped).status()).toBe(200);
  expect(sent.map(decodeURIComponent)).toEqual(["", table]);
  await page.unroute("**/x/postgresql.table.drop**");
  await expect(confirm).toBeHidden({ timeout: 20_000 });
  await expect(
    main(page).getByRole("row").filter({ hasText: table }),
  ).toHaveCount(0, { timeout: 20_000 });
});
