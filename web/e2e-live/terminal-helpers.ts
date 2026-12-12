import type { Page } from "@playwright/test";
import { expect } from "./fixtures";

export function terminal(page: Page) {
  return page.getByRole("application", { name: "Terminal session" });
}

export async function waitConnected(page: Page): Promise<void> {
  await expect(page.locator('[data-test="terminal-status"]')).toHaveText(
    "Connected",
    {
      timeout: 20_000,
    },
  );
}

export async function terminalFind(page: Page, text: string): Promise<void> {
  const find = page.getByRole("textbox", {
    name: "Find in terminal",
    exact: true,
  });
  if (!(await find.isVisible().catch(() => false))) {
    await page.getByRole("button", { name: "Search terminal" }).click();
  }
  await find.fill(text);
  await expect(page.locator('[data-test="terminal-search-count"]')).toHaveText(
    /^[1-9]\d* of \d+$/,
  );
}

export async function closeFind(page: Page): Promise<void> {
  const find = page.getByRole("textbox", {
    name: "Find in terminal",
    exact: true,
  });
  if (await find.isVisible().catch(() => false)) {
    await page.getByRole("button", { name: "Close search" }).click();
  }
}

export async function typeInTerminal(page: Page, line: string): Promise<void> {
  await closeFind(page);
  await terminal(page).click();
  await page.keyboard.type(line);
  await page.keyboard.press("Enter");
}

// Output is checked through a computed value ($((...))) so the typed command
// line itself can never satisfy the search.
export async function expectShellPrints(
  page: Page,
  text: string,
): Promise<void> {
  await terminalFind(page, text);
}
