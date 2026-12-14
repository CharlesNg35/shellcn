import type { Locator, Page } from "@playwright/test";
import { expect, openConnection } from "./fixtures";

// Shared by the SQL and MongoDB console specs.
export async function openTreeItem(page: Page, path: string[]): Promise<void> {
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

export function main(page: Page): Locator {
  return page.getByRole("main");
}

export function editor(page: Page, name = "SQL editor"): Locator {
  return main(page).getByRole("textbox", { name });
}

export function runButton(page: Page, name = "Run query"): Locator {
  return main(page).getByRole("button", { name, exact: true });
}

export async function openConsole(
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

export async function write(page: Page, text: string, name = "SQL editor") {
  await editor(page, name).click();
  await page.keyboard.press("ControlOrMeta+a");
  await page.keyboard.insertText(text);
  await page.keyboard.press("Escape");
}

export function statementTabs(page: Page): Locator {
  return main(page).locator('[data-test="query-statement-tab"]');
}

export function grid(page: Page): Locator {
  return main(page).getByRole("table").last();
}
