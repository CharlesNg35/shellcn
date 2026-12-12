import { expectRow, openTreeItem, test } from "../smoke";

test("swarm smoke: lists the seeded service and node through an agent", async ({
  page,
  connectLive,
}) => {
  await connectLive("swarm");
  await openTreeItem(page, "Services");
  await expectRow(page, "live-svc");

  await openTreeItem(page, "Nodes");
  await expectRow(page, /Ready|ready/);
});
