import {
  createConnection,
  fieldControl,
  openConnection,
  uniqueName,
} from "../fixtures";
import { connectionSpecs } from "../connections";
import { pluginManifest } from "../manifest";
import { expandTree, expect, main, openTreeItem, test } from "../smoke";

test("postgresql table form validates nested columns and drop needs the typed name", async ({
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
  await form.getByRole("button", { name: "Create table", exact: true }).click();
  await expect(form).toBeHidden({ timeout: 20_000 });

  const row = main(page).getByRole("row").filter({ hasText: table }).first();
  await expect(row).toBeVisible({ timeout: 20_000 });
  await row.click();
  await main(page).getByRole("button", { name: "Danger zone" }).first().click();
  await page.getByRole("menuitem", { name: "Drop table" }).click();

  const confirm = page.getByRole("dialog").filter({ hasText: table }).last();
  await expect(confirm).toBeVisible();
  const drop = confirm.getByRole("button", { name: /^Drop/ });
  await expect(drop).toBeDisabled();
  const typed = confirm.getByRole("textbox").last();
  await expect(typed).toBeFocused();
  await page.keyboard.press("Enter");
  await expect(confirm).toBeVisible();
  await typed.fill(table.slice(0, -1));
  await expect(drop).toBeDisabled();
  await typed.fill(table);
  await expect(drop).toBeEnabled();
  await drop.click();
  await expect(confirm).toBeHidden({ timeout: 20_000 });
  await expect(
    main(page).getByRole("row").filter({ hasText: table }),
  ).toHaveCount(0, { timeout: 20_000 });
});
