import { expandTree, expect, main, openTreeItem, test } from "../smoke";
import { snapCurrent } from "../snap";

test("a pasted detail link refetches its row from the list it came from", async ({
  page,
  connectLive,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await connectLive("postgresql");
  await expandTree(page, ["Databases", "shop", "public"]);
  await openTreeItem(page, "customers");
  await expect(
    main(page).getByRole("heading", { name: "public.customers" }),
  ).toBeVisible({ timeout: 20_000 });

  const view = new URL(page.url()).searchParams.get("v") ?? "";
  expect(view).toMatch(/^detail:/);
  expect(view).toContain("p.schema=public");

  // The row lookup on reload asks the scoped list, not the default one.
  const lookups: string[] = [];
  page.on("request", (req) => {
    const url = new URL(req.url());
    if (url.pathname.endsWith("/x/postgresql.tables.list"))
      lookups.push(url.search);
  });
  await page.reload();
  await main(page)
    .getByRole("button", { name: "Connect", exact: true })
    .click();
  await expect
    .poll(() => lookups, { timeout: 20_000 })
    .toContainEqual(expect.stringContaining("p.schema=public"));
  await expect(
    main(page).getByRole("heading", { name: "public.customers" }),
  ).toBeVisible({ timeout: 20_000 });
  await snapCurrent(page, "detail-url-scope");
});
