import { liveShot } from "../screens";
import { expect, test } from "../smoke";

test("Tab from a tab lands on its panel's first control, or on the panel when text leads", async ({
  page,
}) => {
  await page.goto("/settings/users");
  const usersTab = page.getByRole("tab", { name: /Users/ });
  await usersTab.focus();
  await page.keyboard.press("Tab");
  await expect(page.getByRole("button", { name: /New user/ })).toBeFocused();
  await page.keyboard.press("Shift+Tab");
  await expect(usersTab).toBeFocused();

  await page.getByRole("button", { name: "View admin" }).click();
  const overview = page.getByRole("tab", { name: "Overview" });
  await overview.focus();
  await page.keyboard.press("Tab");
  const panel = page.getByRole("tabpanel");
  await expect(panel).toBeFocused();
  const ring = await panel.evaluate((el) => getComputedStyle(el).outlineStyle);
  expect(ring).not.toBe("none");
  const left = (sel: string) =>
    page
      .locator(sel)
      .first()
      .evaluate((el) => el.getBoundingClientRect().left);
  // The band must not shift the panel's text off the tab strip's edge.
  expect(
    Math.abs((await left('[role="tablist"]')) - (await left("dl dt"))),
  ).toBeLessThanOrEqual(1);
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth - innerWidth,
    ),
  ).toBeLessThanOrEqual(0);
  await liveShot(page, "tabpanel-focus-ring", async () => {
    await overview.focus();
    await page.keyboard.press("Tab");
  });
});
