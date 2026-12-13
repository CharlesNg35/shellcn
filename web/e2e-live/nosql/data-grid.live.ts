import { expandTree, expect, grid, main, openTreeItem, test } from "../smoke";
import { snap, snapOverlay } from "../snap";

test("data grid: mongo documents show typed cells, _id and a document tree", async ({
  page,
  connectLive,
}) => {
  await connectLive("mongodb");
  await expandTree(page, ["Databases", "shop"]);
  await openTreeItem(page, "customers");
  const table = grid(page);
  await expect(table.getByText("customer1@example.test").first()).toBeVisible({
    timeout: 30_000,
  });
  const heads = await table
    .locator("thead th[data-col-head]")
    .evaluateAll((ths) => ths.map((th) => th.getAttribute("data-col-head")));
  expect(heads.slice(0, 3)).toEqual(["_id", "name", "email"]);
  expect(heads).toEqual(
    expect.arrayContaining(["balance", "createdAt", "address", "tags"]),
  );

  const first = table.locator("tbody tr").first();
  await expect(first.locator('td[data-col="balance"]')).toHaveText("1.01");
  await expect(first.locator('td[data-col="balance"] > span')).toHaveClass(
    /justify-end/,
  );
  await expect(first.locator('td[data-col="address"]')).toContainText(
    'street: "1 Main Street"',
  );
  await snap(page, "documents");

  await first.locator('td[data-col="address"]').click({ button: "right" });
  await page
    .locator('[data-test="grid-context-menu"]')
    .getByRole("menuitem", { name: "View row" })
    .click();
  const viewer = page.locator('[data-test="value-viewer"]');
  await expect(viewer.getByRole("tree")).toBeVisible();
  await expect(viewer).toContainText("geo");
  await snapOverlay(page, "document-tree");
  await viewer.getByRole("tab", { name: "JSON" }).click();
  await expect(viewer).toContainText('"city": "Zürich"');
  await page.keyboard.press("Escape");

  await openTreeItem(page, "types");
  await expect(table.getByText("decimal128").first()).toBeVisible({
    timeout: 30_000,
  });
  const decimal = table
    .locator("tbody tr")
    .filter({ hasText: "decimal128" })
    .locator('td[data-col="value"]');
  await expect(decimal).toHaveText("12345678901234567890.123456789");
  await expect(main(page)).not.toContainText("$numberDecimal");
  await snap(page, "types");
});
