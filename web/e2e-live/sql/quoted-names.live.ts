import type { Page } from "@playwright/test";
import type { LiveProtocol } from "../connections";
import type { SqlEngine } from "../sqlTables";
import { liveShot } from "../screens";
import { fieldControl } from "../fixtures";
import {
  expandTree,
  expect,
  expectRow,
  grid,
  main,
  openTreeItem,
  test,
} from "../smoke";

interface Target {
  engine: SqlEngine;
  protocol: LiveProtocol;
  path: string[];
  container: string;
}

const targets: Record<string, Target> = {
  postgresql: {
    engine: "postgres",
    protocol: "postgresql-writable",
    path: ["Databases", "shop", "public"],
    container: "public",
  },
  mysql: {
    engine: "mysql",
    protocol: "mysql-writable",
    path: ["Databases", "shop"],
    container: "shop",
  },
};

async function openCreateTable(page: Page, target: Target) {
  await openTreeItem(page, target.container);
  await main(page).getByRole("tab", { name: "Tables" }).click();
  await expect(grid(page).getByRole("row").nth(1)).toBeVisible({
    timeout: 20_000,
  });
  const dialog = page.getByRole("dialog", { name: "Create table" });
  await expect(async () => {
    await main(page).getByRole("button", { name: "Create table" }).click();
    await expect(dialog).toBeVisible({ timeout: 2_000 });
  }).toPass({ timeout: 20_000 });
  return dialog;
}

for (const [engine, target] of Object.entries(targets)) {
  test(`${engine}: create, browse and rename a table with an unusual name`, async ({
    page,
    connectLive,
    sqlTables,
  }) => {
    const suffix = Date.now().toString(36).slice(-4);
    const table = `Q3 Report ✓ ${suffix}`;
    const renamed = `Q3 "Final" ${suffix}`;
    sqlTables(target.engine, table, renamed);
    const column = `Unit "Price"`;

    await connectLive(target.protocol);
    await expandTree(page, target.path);

    const dialog = await openCreateTable(page, target);
    await (await fieldControl(dialog, "name")).fill(` ${table}`);
    await (await fieldControl(dialog, "columns[0].name")).fill(column);
    await (await fieldControl(dialog, "columns[0].type")).fill("text");
    await page.getByRole("option", { name: "text", exact: true }).click();
    await dialog.getByRole("button", { name: "Create table" }).click();
    await expect(
      dialog.getByText(
        /^Names cannot start or end with a space and are limited to 6[34] /,
      ),
    ).toBeVisible();
    await liveShot(page, `${engine}-create-leading-space`);

    await (await fieldControl(dialog, "name")).fill(table);
    await liveShot(page, `${engine}-create-filled`);
    await dialog.getByRole("button", { name: "Create table" }).click();
    await expect(dialog).toBeHidden();
    await expect(page.getByText("Table created")).toBeVisible();
    await liveShot(page, `${engine}-created-toast`);

    await expandTree(page, target.path);
    await openTreeItem(page, table);
    await main(page).getByRole("tab", { name: "Columns" }).click();
    await expectRow(page, column);
    await liveShot(page, `${engine}-created-columns`);

    await main(page)
      .getByRole("button", { name: "Rename table" })
      .first()
      .click();
    const rename = page.getByRole("dialog", { name: "Rename table" });
    await expect(rename.getByRole("textbox")).toBeFocused();
    await page.keyboard.type(renamed);
    await liveShot(page, `${engine}-rename-filled`);
    await page.keyboard.press("Enter");
    await expect(rename).toBeHidden();
    await expandTree(page, target.path);
    await expect(
      main(page).getByRole("treeitem", { name: renamed, exact: true }),
    ).toBeVisible({ timeout: 20_000 });
    await liveShot(page, `${engine}-renamed`);
  });
}
