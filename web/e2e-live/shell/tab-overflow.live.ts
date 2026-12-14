import { snapCurrent } from "../snap";
import { expect, main, test } from "../smoke";

test("an overflowing tab list fades at the edge it continues past", async ({
  page,
  connectLive,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await connectLive("server_monitor");
  await page.setViewportSize({ width: 1024, height: 768 });
  const tablist = main(page).locator('[data-pc-name="tablist"]').first();
  const content = tablist.locator(':scope > [data-pc-section="content"]');
  const next = tablist.locator(':scope > [data-pc-section="nextbutton"]');
  await expect(next).toBeVisible({ timeout: 20_000 });

  const fades = () =>
    content.evaluate((el) => {
      const style = getComputedStyle(el);
      return {
        start: style.getPropertyValue("--tab-fade-start").trim(),
        end: style.getPropertyValue("--tab-fade-end").trim(),
        masked: style.maskImage !== "none",
      };
    });
  // Only the far edge fades while the list sits at its start.
  await expect.poll(fades).toEqual({ start: "", end: "4rem", masked: true });
  await snapCurrent(page, "tab-overflow-start");

  await next.click();
  await expect(
    tablist.locator(':scope > [data-pc-section="prevbutton"]'),
  ).toBeVisible();
  await expect.poll(async () => (await fades()).start).toBe("4rem");
  await snapCurrent(page, "tab-overflow-scrolled");

  // A tab reached by keyboard past the edge is never faded.
  const tabs = tablist.getByRole("tab");
  await tabs.first().focus();
  await page.keyboard.press("End");
  const last = tabs.last();
  await expect(last).toBeFocused();
  await expect
    .poll(() => content.evaluate((el) => getComputedStyle(el).maskImage))
    .toBe("none");
  await snapCurrent(page, "tab-overflow-focused-end");
  await page.keyboard.press("Home");
  await expect(tabs.first()).toBeFocused();
  expect(await content.evaluate((el) => getComputedStyle(el).maskImage)).toBe(
    "none",
  );
});
