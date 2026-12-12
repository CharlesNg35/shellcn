import { expandTree, expect, main, test } from "../smoke";

test("ldap smoke: browses the seeded directory tree", async ({
  page,
  connectLive,
}) => {
  await connectLive("ldap");
  await expandTree(page, ["Directory", "dc=live"]);
  await expect(
    main(page)
      .getByRole("treeitem", { name: /^ou=people/ })
      .first(),
  ).toBeVisible({ timeout: 20_000 });
  await expandTree(page, ["ou=people"]);
  await expect(
    main(page)
      .getByRole("treeitem", { name: /^uid=user1$/ })
      .first(),
  ).toBeVisible({ timeout: 20_000 });
});
