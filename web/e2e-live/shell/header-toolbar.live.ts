import type { Page } from "@playwright/test";
import { a11yViolations } from "../a11y";
import { snapCurrent } from "../snap";
import { expect, main, test } from "../smoke";

function toolbar(page: Page, name: string) {
  return main(page).getByRole("toolbar", { name, exact: true });
}

async function focusedLabel(page: Page): Promise<string> {
  return page.evaluate(() => {
    const el = document.activeElement;
    return el?.getAttribute("aria-label") ?? el?.textContent?.trim() ?? "";
  });
}

test("workspace header: each toolbar is one tab stop the arrows move through", async ({
  page,
  connectLive,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await connectLive("kubernetes");

  const actions = toolbar(page, "Connection actions");
  const session = toolbar(page, "Connection");
  await expect(
    actions.getByRole("button", { name: "Cluster Shell" }),
  ).toBeVisible();
  await expect(
    session.getByRole("button", { name: "Disconnect" }),
  ).toBeVisible();
  for (const bar of [actions, session]) {
    await expect(bar.locator('[tabindex="0"]')).toHaveCount(1);
  }

  await actions.getByRole("button", { name: "Cluster Shell" }).focus();
  await page.keyboard.press("ArrowRight");
  expect(await focusedLabel(page)).toBe("Apply YAML");
  await page.keyboard.press("Tab");
  expect(await focusedLabel(page)).toBe("Disconnect");
  await page.keyboard.press("End");
  expect(await focusedLabel(page)).toBe("Delete connection");
  await page.keyboard.press("ArrowRight");
  expect(await focusedLabel(page)).toBe("Disconnect");
  await page.keyboard.press("Shift+Tab");
  expect(await focusedLabel(page)).toBe("Apply YAML");
  await page.keyboard.press("Tab");
  expect(await focusedLabel(page)).toBe("Disconnect");
  await snapCurrent(page, "header-toolbar-focus");
  await expect(
    a11yViolations(page, { include: '[role="toolbar"]' }),
  ).resolves.toEqual([]);
});
