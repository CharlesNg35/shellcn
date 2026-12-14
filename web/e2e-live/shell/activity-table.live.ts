import { liveShot } from "../screens";
import { expect, test } from "../smoke";

test("the activity table fits its column at narrow widths without sideways scrolling", async ({
  page,
}) => {
  for (const width of [1440, 1024, 700]) {
    await page.setViewportSize({ width, height: 900 });
    await page.goto("/settings/activity");
    const scroller = page.locator('[data-pc-section="tablecontainer"]');
    await expect(scroller.locator("tbody tr").first()).toBeVisible();
    const overflow = await scroller.evaluate(
      (el) => el.scrollWidth - el.clientWidth,
    );
    expect(overflow, `${width}px`).toBeLessThanOrEqual(1);
    if (width === 700) await liveShot(page, "activity-700");
  }
});
