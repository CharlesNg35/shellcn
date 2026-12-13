import { liveShot } from "../screens";
import { expandTree, expect, main, openTreeItem, test } from "../smoke";

test("every row of an entry's Identity card has a partner or spans the card", async ({
  page,
  connectLive,
}) => {
  await connectLive("ldap");
  await expandTree(page, ["Directory", "dc=live", "ou=people"]);
  await openTreeItem(page, "uid=user1");
  const card = main(page)
    .locator('[data-pc-name="panel"]')
    .filter({ hasText: "Identity" })
    .first();
  const rows = card.locator("dl > [data-field]");
  await expect(rows.first()).toBeVisible({ timeout: 20_000 });
  const boxes = await rows.evaluateAll((els) =>
    els.map((el) => el.getBoundingClientRect()),
  );
  const full = Math.max(...boxes.map((b) => b.width));
  for (const b of boxes) {
    if (b.width >= full - 1) continue;
    const partner = boxes.some((o) => o !== b && Math.abs(o.top - b.top) < 1);
    expect(partner, "a half-width row sits alone").toBe(true);
  }
  await liveShot(page, "ldap-identity");
});
