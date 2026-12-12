import { expandTree, expect, main, openTreeItem, test } from "../smoke";

test("mongodb smoke: browses seeded collections and documents", async ({
  page,
  connectLive,
}) => {
  await connectLive("mongodb");
  await expandTree(page, ["Databases", "shop"]);
  await openTreeItem(page, "customers");
  await expect(
    main(page).getByText("customer1@example.test").first(),
  ).toBeVisible({
    timeout: 30_000,
  });
});
