import { expect, grid, main, openTreeItem, test } from "../smoke";
import { snapCurrent } from "../snap";

test("a menu button in a toolbar opens with ArrowDown; Left and Right move along", async ({
  page,
  connectLive,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await connectLive("docker");
  await openTreeItem(page, "Containers");
  const first = grid(page).getByRole("row").nth(1);
  await first.getByRole("checkbox").check();

  const bar = main(page).getByRole("toolbar", { name: "Selection actions" });
  const lifecycle = bar.getByRole("button", { name: "Lifecycle", exact: true });
  await lifecycle.focus();
  await page.keyboard.press("ArrowDown");
  const menu = page.getByRole("menu");
  await expect(menu).toBeVisible();
  await expect(lifecycle).not.toBeFocused();
  await snapCurrent(page, "toolbar-menu-arrowdown");
  await page.keyboard.press("Escape");
  await expect(menu).toBeHidden();

  await lifecycle.focus();
  await page.keyboard.press("ArrowRight");
  await expect(lifecycle).not.toBeFocused();
  await expect(menu).toBeHidden();
});
