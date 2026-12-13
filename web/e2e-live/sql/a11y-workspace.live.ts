import { expectNoA11yIssues } from "../a11y";
import {
  expandTree,
  expect,
  expectRow,
  main,
  openTreeItem,
  test,
} from "../smoke";

test("a database workspace with its resource tree, and a table has no serious axe issues", async ({
  page,
  connectLive,
}) => {
  await connectLive("postgresql");
  await expandTree(page, ["Databases"]);
  await openTreeItem(page, "shop");
  await expect(main(page).getByRole("tab").first()).toBeVisible({
    timeout: 30_000,
  });
  await expectNoA11yIssues(page, "postgresql database");

  await expandTree(page, ["shop", "public"]);
  await openTreeItem(page, "customers");
  await expectRow(page, "user1@example.test");
  await expectNoA11yIssues(page, "postgresql table");
});
