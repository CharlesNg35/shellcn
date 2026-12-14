import { expandTree, expect, openTreeItem, test } from "../smoke";
import {
  detailHeader,
  atEachWidth,
  inlineActions,
} from "../detail-header-fit-helpers";

test("ldap: an entry's title keeps its room beside the header actions", async ({
  page,
  connectLive,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await connectLive("ldap");
  await expandTree(page, ["Directory"]);
  await openTreeItem(page, "dc=live");
  const header = detailHeader(page);
  await expect(header.getByRole("heading", { name: "dc=live" })).toBeVisible({
    timeout: 20_000,
  });
  const actions = await inlineActions(header);
  expect(actions.length).toBeGreaterThan(1);
  await atEachWidth(page, "ldap-entry-header", actions);
});
