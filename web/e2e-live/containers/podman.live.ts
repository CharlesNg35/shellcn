import { expectRow, openTreeItem, test } from "../smoke";

test("podman smoke: lists seeded containers and pods through an agent", async ({
  page,
  connectLive,
}) => {
  await connectLive("podman");
  await openTreeItem(page, "Containers");
  await expectRow(page, "live-logger");
  await expectRow(page, "live-stopped");

  await openTreeItem(page, "Pods");
  await expectRow(page, "live-pod");
});
