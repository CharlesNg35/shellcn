import type { Page } from "@playwright/test";
import { createLiveConnection } from "../connections";
import { expect, openConnection, test } from "../fixtures";
import { closeFind, terminal, waitConnected } from "../terminal-helpers";

let name = "";

test.beforeAll(async ({ browser }) => {
  const page = await browser.newPage();
  ({ name } = await createLiveConnection(page, "redis"));
  await page.close();
});

async function matchCount(page: Page, text: string): Promise<number> {
  const find = page.getByRole("textbox", {
    name: "Find in terminal",
    exact: true,
  });
  if (!(await find.isVisible().catch(() => false))) {
    await page.getByRole("button", { name: "Search terminal" }).click();
  }
  await find.fill(text);
  const count = page.locator('[data-test="terminal-search-count"]');
  await expect(count).toHaveText(/ of \d+$|No results/);
  const match = /of (\d+)$/.exec((await count.textContent()) ?? "");
  return match ? Number(match[1]) : 0;
}

async function openConsole(page: Page): Promise<void> {
  await openConnection(page, name);
  await page.getByRole("tab", { name: "Console" }).click();
  await waitConnected(page);
  await terminal(page).click();
}

test("edits lines with arrows, history and multibyte backspace", async ({
  page,
}) => {
  await openConsole(page);
  await page.keyboard.type("ECHO left-ok");
  await page.keyboard.press("ArrowLeft");
  await page.keyboard.press("ArrowLeft");
  await page.keyboard.type("X");
  await page.keyboard.press("Enter");
  await expect.poll(() => matchCount(page, "left-Xok")).toBe(2);
  await closeFind(page);

  await terminal(page).click();
  await page.keyboard.press("ArrowUp");
  await page.keyboard.press("Enter");
  await expect.poll(() => matchCount(page, "left-Xok")).toBe(4);
  await closeFind(page);

  await terminal(page).click();
  await page.keyboard.type("ECHO bé");
  await page.keyboard.press("Backspace");
  await page.keyboard.type("x漢🚀");
  await page.keyboard.press("Enter");
  await expect.poll(() => matchCount(page, "bx漢🚀")).toBe(2);
  expect(await matchCount(page, "[A")).toBe(0);
});

test("keeps the console open on Ctrl+C and clears the line", async ({
  page,
}) => {
  await openConsole(page);
  await page.keyboard.type("ECHO never-run");
  await page.keyboard.press("Control+C");
  await page.keyboard.type("ECHO after-interrupt");
  await page.keyboard.press("Enter");
  await expect.poll(() => matchCount(page, "after-interrupt")).toBe(2);
  expect(await matchCount(page, "never-runECHO")).toBe(0);
  await expect(page.locator('[data-test="terminal-status"]')).toHaveText(
    "Connected",
  );
});
