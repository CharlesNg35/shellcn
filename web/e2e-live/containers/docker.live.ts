import { expectRow, openTreeItem, test } from "../smoke";

test("docker smoke: lists seeded containers and networks through an agent", async ({
  page,
  connectLive,
}) => {
  await connectLive("docker");
  await openTreeItem(page, "Containers");
  await expectRow(page, "live-logger");
  await expectRow(page, "live-stopped");

  await openTreeItem(page, "Networks");
  await expectRow(page, "live-net");
});
