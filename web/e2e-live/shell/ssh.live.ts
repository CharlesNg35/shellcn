import type { Page } from "@playwright/test";
import { expect, main, test } from "../smoke";

async function terminalShows(page: Page, text: string): Promise<void> {
  const find = page.getByLabel("Find in terminal");
  if (!(await find.isVisible().catch(() => false))) {
    await page.getByRole("button", { name: "Show terminal controls" }).click();
    await page.getByRole("button", { name: "Search terminal" }).click();
  }
  await find.fill(text);
  await expect(page.getByText(/^[1-9]\d*\/\d+$/)).toBeVisible({
    timeout: 20_000,
  });
}

test("ssh smoke: terminal runs a command and files list the home", async ({
  page,
  connectLive,
}) => {
  await connectLive("ssh");
  const terminal = page.getByRole("application", { name: "Terminal session" });
  await expect(
    terminal
      .getByRole("listitem")
      .filter({ hasText: /\$\s*$/ })
      .first(),
  ).toBeVisible({ timeout: 30_000 });
  await terminal.click();
  await page.keyboard.type("echo smoke-$((6*7))");
  await page.keyboard.press("Enter");
  await terminalShows(page, "smoke-42");

  await main(page).getByRole("tab", { name: "Files" }).click();
  await expect(
    main(page)
      .getByText(/^\d+ items?$/)
      .first(),
  ).toBeVisible({
    timeout: 20_000,
  });
});
