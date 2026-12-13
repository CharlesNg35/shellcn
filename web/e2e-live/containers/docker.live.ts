import { mkdirSync } from "node:fs";
import { live } from "../env";
import { expect, expectRow, grid, openTreeItem, test } from "../smoke";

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
  const created = grid(page).getByRole("columnheader", { name: /Created/ });
  await created.scrollIntoViewIfNeeded();
  await expect(created).toBeVisible();
  const net = grid(page).getByRole("row").filter({ hasText: "live-net" });
  await expect(net).toContainText(/\d/);
  await expect(net).not.toContainText(/\+0000|UTC|Invalid/);
  const dir = `${live.root}/tmp/screens/actions-backend`;
  mkdirSync(dir, { recursive: true });
  await page.screenshot({ path: `${dir}/docker-networks-created.png` });
});
