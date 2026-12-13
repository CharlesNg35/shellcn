import {
  expandTree,
  expect,
  expectRow,
  grid,
  openTreeItem,
  test,
} from "../smoke";
import { snap, snapOverlay } from "../snap";

test("data grid: kubernetes pods show every declared column with a scroll hint", async ({
  page,
  connectLive,
}) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await connectLive("kubernetes");
  await expandTree(page, ["Workloads"]);
  await openTreeItem(page, "Pods");
  await expectRow(page, "live-web");
  const heads = await grid(page)
    .locator("thead th[data-col-head]")
    .evaluateAll((ths) => ths.map((th) => th.getAttribute("data-col-head")));
  expect(heads).toEqual(
    expect.arrayContaining(["restarts", "node", "podIP", "age"]),
  );
  const name = grid(page).locator("thead th[data-col-head]").first();
  await expect(name).toHaveAttribute("data-sticky", "left");
  await snap(page, "pods-1280");

  const status = grid(page)
    .locator("tbody tr")
    .filter({ hasText: "live-web" })
    .first()
    .locator('td[data-col="status"] [data-pc-name="tag"]');
  const clipped = await status.evaluate(
    (el) =>
      el.scrollWidth > el.clientWidth ||
      el.getBoundingClientRect().right >
        el.closest("td")!.getBoundingClientRect().right,
  );
  expect(clipped).toBe(false);

  const hint = page.locator('[data-test="scroll-hint"]');
  const age = grid(page).locator('thead th[data-col-head="age"]');
  // Each click scrolls one page smoothly; keep paging until the hint goes away.
  for (let i = 0; i < 6 && (await hint.isVisible()); i++) {
    await hint.click();
    await page.waitForTimeout(500);
  }
  await expect(age).toBeInViewport();

  await page.setViewportSize({ width: 1920, height: 1080 });
  await snap(page, "pods-1920");

  await grid(page)
    .locator("tbody tr")
    .filter({ hasText: "live-web" })
    .first()
    .locator('[data-test="row-menu-button"]')
    .click();
  const menu = page.locator('[data-test="grid-row-menu"]');
  await expect(menu).toBeVisible();
  await expect(menu.getByRole("menuitem").first()).toBeVisible();
  await snapOverlay(page, "pod-row-menu");
  await page.keyboard.press("Escape");
});
