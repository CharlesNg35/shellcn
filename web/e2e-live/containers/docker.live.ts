import { liveShot } from "../screens";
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
  const headers = await grid(page).getByRole("columnheader").allTextContents();
  const at = headers.findIndex((h) => /Created/.test(h));
  expect(at).toBeGreaterThanOrEqual(0);
  const cell = grid(page)
    .getByRole("row")
    .filter({ hasText: "live-net" })
    .getByRole("gridcell")
    .nth(at);
  // A formatted local date and time, not the raw RFC3339 or Go time string.
  await expect(cell).toHaveText(/\b20\d{2}\b.*\d{1,2}:\d{2}/);
  await expect(cell).not.toHaveText(/\dT\d|\+0000|UTC|Invalid/);
  await liveShot(page, "docker-networks-created");
});
