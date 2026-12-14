import { snapCurrent } from "../snap";
import {
  expandTree,
  expect,
  expectRow,
  main,
  openTreeItem,
  test,
} from "../smoke";
import { sweep } from "../column-sizing-helpers";

test("column sizing: kubernetes pods", async ({ page, connectLive }) => {
  await connectLive("kubernetes");
  await expandTree(page, ["Workloads"]);
  await openTreeItem(page, "Pods");
  await expectRow(page, "live-web");
  await sweep(page, "k8s-pods");
});

test("column sizing: a table in an overview card is compact", async ({
  page,
  connectLive,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await connectLive("kubernetes");
  await openTreeItem(page, "Overview");
  const card = main(page)
    .locator("section, article, [data-cell]")
    .filter({ has: page.locator('[data-test="data-grid"]') })
    .first();
  await expect(card.locator("tbody tr").first()).toBeVisible({
    timeout: 30_000,
  });
  await expect(card.getByRole("columnheader").first()).toBeVisible();
  await expect(card.getByRole("textbox", { name: "Filter rows" })).toHaveCount(
    0,
  );
  await expect(card.locator('[data-pc-name="paginator"]')).toHaveCount(0);
  await snapCurrent(page, "k8s-overview-compact-1440");
});
