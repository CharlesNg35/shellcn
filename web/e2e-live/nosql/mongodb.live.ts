import { expandTree, expect, main, openTreeItem, test } from "../smoke";
import { snap } from "../snap";

test("mongodb smoke: browses seeded collections and documents", async ({
  page,
  connectLive,
}) => {
  await connectLive("mongodb");
  await expandTree(page, ["Databases", "shop"]);
  await openTreeItem(page, "customers");
  await expect(
    main(page).getByText("customer1@example.test").first(),
  ).toBeVisible({
    timeout: 30_000,
  });
});

test("mongodb overview: traffic reads the server's nested status documents", async ({
  page,
  connectLive,
}) => {
  await connectLive("mongodb");
  await openTreeItem(page, "Overview");
  // A Traffic stat tile: its label carries a title, its value follows.
  const value = (label: string) =>
    main(page).locator(`p[title="${label}"] + p`).first();
  await expect(value("Connections")).toHaveText(/^\d/, { timeout: 30_000 });
  await expect(value("Requests")).toHaveText(/^\d/);
  await main(page)
    .getByText("Traffic", { exact: true })
    .scrollIntoViewIfNeeded();
  await snap(page, "mongo-overview-traffic");
});
