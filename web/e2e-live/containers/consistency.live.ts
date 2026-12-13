import { expect, expectRow, main, openTreeItem, test } from "../smoke";
import {
  shots,
  detailHeader,
  solidButtons,
  openRow,
} from "../consistency-helpers";

test("docker: one primary per toolbar, quiet detail header, dense overview with links", async ({
  page,
  connectLive,
}) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  await connectLive("docker");
  await openTreeItem(page, "Images");
  await expectRow(page, "alpine");
  const toolbar = main(page)
    .getByRole("button", { name: "Pull image" })
    .locator("xpath=..");
  expect(await solidButtons(toolbar)).toEqual(["Pull image"]);
  await expect(
    main(page).getByRole("button", { name: "Prune dangling" }),
  ).toBeVisible();
  await shots(page, "docker-images-toolbar");

  await openTreeItem(page, "Containers");
  await expectRow(page, "live-logger");
  await openRow(page, "live-logger");
  const header = detailHeader(page);
  await expect(header.getByRole("button", { name: "Remove" })).toBeVisible({
    timeout: 20_000,
  });
  expect(await solidButtons(header)).toEqual([]);
  const labels = await header
    .getByRole("button")
    .evaluateAll((els) => els.map((el) => el.getAttribute("aria-label")));
  expect(labels.at(-1)).toBe("Remove");

  const fields = main(page).locator("[data-field]");
  await expect(fields.filter({ hasText: "live-logger" }).first()).toBeVisible({
    timeout: 20_000,
  });
  const health = fields.filter({
    has: page.getByText("Health", { exact: true }),
  });
  await expect(health.locator("dd")).toHaveText("—No value");
  const started = main(page)
    .locator("[data-field]")
    .filter({ has: page.getByText("Started", { exact: true }) })
    .locator("time");
  await expect(started).toHaveText(/ago|just now/);
  await expect(started).toHaveAttribute("title", /\d/);
  await shots(page, "docker-container-overview");

  await main(page)
    .getByRole("button", { name: /^Open .*alpine/ })
    .first()
    .click();
  await expect(detailHeader(page).getByRole("heading")).toContainText(
    "alpine",
    { timeout: 20_000 },
  );
  await shots(page, "docker-image-from-link");
});
