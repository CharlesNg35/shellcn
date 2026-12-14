import { snap } from "../snap";
import { expect, main, test } from "../smoke";

test.use({ video: "on" });

test("a cluster plugin lands on its overview", async ({
  page,
  connectLive,
}) => {
  await connectLive("kubernetes");
  const tabs = main(page).getByRole("group", { name: "Open views" });
  await expect(tabs.locator('[aria-current="page"]')).toContainText("Overview");
  await expect(
    main(page).getByRole("treeitem", { name: "Overview", exact: true }),
  ).toBeVisible();
  await snap(page, "kubernetes-landing");
});
