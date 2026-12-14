import { snap } from "../snap";
import { expectRow, grid, main, openTreeItem, test } from "../smoke";
import {
  expectShellPrints,
  typeInTerminal,
  waitConnected,
} from "../terminal-helpers";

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

test("a podman container's Exec tab opens a working shell", async ({
  page,
  connectLive,
}) => {
  await connectLive("podman");
  await openTreeItem(page, "Containers");
  await expectRow(page, "live-idle");
  await grid(page)
    .getByRole("row")
    .filter({ hasText: "live-idle" })
    .first()
    .getByRole("gridcell")
    .nth(1)
    .click();
  await main(page).getByRole("tab", { name: "Exec" }).click();
  await waitConnected(page);

  await typeInTerminal(page, "echo podman-$((40+2))");
  await expectShellPrints(page, "podman-42");
  await snap(page, "podman-exec");
});
