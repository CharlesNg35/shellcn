import {
  expandTree,
  expectQuotedTable,
  expectRow,
  openTreeItem,
  test,
} from "../smoke";

test("postgresql smoke: browses seeded schemas and table rows", async ({
  page,
  connectLive,
}) => {
  await connectLive("postgresql");
  await expandTree(page, ["Databases", "shop", "public"]);
  await openTreeItem(page, "customers");
  await expectRow(page, "user1@example.test");
});

test("postgresql: opens a table whose name needs quoting", async ({
  page,
  connectLive,
}) => {
  await connectLive("postgresql");
  await expandTree(page, ["Databases", "shop", "public"]);
  await expectQuotedTable(
    page,
    "Mixed Case Table",
    "quoted identifiers",
    "Weird Column",
    "postgresql",
  );
});
