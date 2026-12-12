import { expandTree, expectRow, openTreeItem, test } from "../smoke";

test("kubernetes smoke: lists seeded namespaces and deployments", async ({
  page,
  connectLive,
}) => {
  await connectLive("kubernetes");
  await openTreeItem(page, "Namespaces");
  await expectRow(page, "live");

  await expandTree(page, ["Workloads"]);
  await openTreeItem(page, "Deployments");
  await expectRow(page, "live-web");
});
