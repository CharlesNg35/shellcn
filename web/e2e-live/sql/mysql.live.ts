import { expandTree, expectRow, openTreeItem, test } from "../smoke";

test("mysql smoke: browses the seeded database and table rows", async ({
  page,
  connectLive,
}) => {
  await connectLive("mysql");
  await expandTree(page, ["Databases", "shop"]);
  await openTreeItem(page, "customers");
  await expectRow(page, "user1@example.test");
});
