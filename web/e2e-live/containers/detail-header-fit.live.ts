import { expect, expectRow, grid, openTreeItem, test } from "../smoke";
import {
  detailHeader,
  atEachWidth,
  inlineActions,
} from "../detail-header-fit-helpers";

test("docker: a container's title keeps its room beside the header actions", async ({
  page,
  connectLive,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await connectLive("docker");
  await openTreeItem(page, "Containers");
  await expectRow(page, "live-logger");
  await grid(page)
    .getByRole("row")
    .filter({ hasText: "live-logger" })
    .first()
    .getByRole("gridcell")
    .nth(1)
    .click();
  const header = detailHeader(page);
  await expect(header.getByRole("button", { name: "Remove" })).toBeVisible({
    timeout: 20_000,
  });
  const actions = await inlineActions(header);
  await atEachWidth(page, "docker-container-header", actions);
});
