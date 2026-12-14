import {
  expandTree,
  expect,
  expectRow,
  grid,
  main,
  openTreeItem,
  test,
} from "../smoke";
import { WIDTHS, sweep } from "../column-sizing-helpers";

test("column sizing: mysql processlist keeps State on screen", async ({
  page,
  connectLive,
}) => {
  await connectLive("mysql");
  await openTreeItem(page, "Server activity");
  await main(page).getByRole("tab", { name: "Processlist" }).click();
  await main(page).getByRole("switch", { name: "Hide sleeping" }).click();
  await expectRow(page, "Daemon");
  // State is the column a reader scans; long Query text must not push it off.
  const state = grid(page).locator('thead th[data-col-head="state"]');
  for (const width of WIDTHS) {
    await page.setViewportSize({ width, height: 900 });
    await expect(state).toBeInViewport({ ratio: 1 });
  }
  await sweep(page, "mysql-processlist");
});

test("column sizing: postgresql sessions and a wide table", async ({
  page,
  connectLive,
}) => {
  await connectLive("postgresql");
  await openTreeItem(page, "Server activity");
  await main(page).getByRole("tab", { name: "Sessions" }).click();
  await expect(grid(page).locator("tbody tr").first()).toBeVisible();
  await sweep(page, "pg-sessions");

  await expandTree(page, ["Databases", "shop", "public"]);
  await openTreeItem(page, "wide_table");
  await expectRow(page, "value 1");
  const fits = await sweep(page, "pg-wide-table");
  for (const f of fits) expect(f.hint).toBe(true);

  // A dragged width is remembered per table; a double-click on the border
  // and "Autofit all columns" both bring the fitted width back.
  const first = grid(page).locator("thead th[data-col-head]").nth(1);
  const width = async () => Math.round((await first.boundingBox())!.width);
  const fitted = await width();
  const handle = first.locator('[data-test="column-resize-handle"]');
  async function drag(): Promise<void> {
    const box = (await handle.boundingBox())!;
    await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
    await page.mouse.down();
    await page.mouse.move(box.x + 200, box.y + box.height / 2, { steps: 5 });
    await page.mouse.up();
    await expect.poll(width).toBeGreaterThan(fitted + 150);
  }
  await drag();
  const dragged = await width();
  await page.reload();
  await main(page)
    .getByRole("button", { name: "Connect", exact: true })
    .click();
  await expandTree(page, ["Databases", "shop", "public"]);
  await openTreeItem(page, "wide_table");
  await expectRow(page, "value 1");
  await expect.poll(width).toBe(dragged);
  await handle.dblclick();
  await expect.poll(width).toBe(fitted);

  await drag();
  await main(page).locator('[data-test="column-chooser"]').click();
  await page.locator('[data-test="column-autofit-all"]').click();
  await page.keyboard.press("Escape");
  await expect.poll(width).toBe(fitted);
});
