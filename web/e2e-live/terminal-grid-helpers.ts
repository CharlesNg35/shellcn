import type { Page } from "@playwright/test";
import { expect } from "./fixtures";

// Panes of hidden terminal tabs stay mounted; only the visible tab counts.
export const panes = (page: Page) =>
  page.locator("[data-terminal-grid-pane]:visible");
export const statuses = (page: Page) =>
  panes(page).locator('[data-test="terminal-status"]');

export async function allConnected(page: Page, count: number): Promise<void> {
  await expect(panes(page)).toHaveCount(count, { timeout: 30_000 });
  await expect(statuses(page)).toHaveText(Array(count).fill("Connected"), {
    timeout: 60_000,
  });
}

export async function focusPane(page: Page, index: number): Promise<void> {
  await panes(page)
    .nth(index)
    .locator(".xterm-screen")
    .click({ timeout: 10_000 });
}

export async function split(
  page: Page,
  index: number,
  key: "D" | "E",
): Promise<void> {
  const before = await panes(page).count();
  await focusPane(page, index);
  await page.keyboard.press(`Control+Shift+${key}`);
  await expect(panes(page)).toHaveCount(before + 1, { timeout: 10_000 });
}

export async function reset(page: Page): Promise<void> {
  if ((await panes(page).count()) <= 1) return;
  await page.getByRole("button", { name: "Reset terminal workspace" }).click();
  await page.getByRole("button", { name: "Reset", exact: true }).click();
  await allConnected(page, 1);
}

export async function buildGrid(page: Page, side: number): Promise<number> {
  const started = Date.now();
  await reset(page);
  for (let c = 1; c < side; c += 1) await split(page, c - 1, "D");
  const columns = await panes(page).evaluateAll((els) =>
    els.map((el) => el.getAttribute("data-pane-id")),
  );
  for (const id of columns) {
    for (let r = 1; r < side; r += 1) {
      const index = await panes(page).evaluateAll((els, target) => {
        // The newest pane of this column is the last one after the column's root.
        const ids = els.map((el) => el.getAttribute("data-pane-id"));
        return ids.indexOf(target);
      }, id);
      await split(page, index + r - 1, "E");
    }
  }
  await allConnected(page, side * side);
  return Date.now() - started;
}

export async function broadcastLine(page: Page, line: string): Promise<void> {
  await focusPane(page, 0);
  await page.keyboard.press("Control+Shift+B");
  await page.keyboard.type(line);
  await page.keyboard.press("Enter");
  await page.keyboard.press("Control+Shift+B");
}
