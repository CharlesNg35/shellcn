import { expectNoA11yIssues } from "../a11y";
import { liveShot } from "../screens";
import { expandTree, expect, main, openTreeItem, test } from "../smoke";

test("a document's disclosure rows are at least 24px tall", async ({
  page,
  connectLive,
}) => {
  await connectLive("mongodb");
  await expandTree(page, ["Databases", "shop"]);
  await openTreeItem(page, "customers");
  await main(page).getByText("customer1@example.test").first().click();
  const summaries = main(page).locator("details > summary");
  await expect(summaries.first()).toBeVisible({ timeout: 20_000 });
  for (const summary of await summaries.all()) {
    const box = await summary.boundingBox();
    expect(box?.height ?? 0).toBeGreaterThanOrEqual(24);
  }
  await expectNoA11yIssues(page, "mongo document", { include: "main" });
  await liveShot(page, "mongo-document");
});
