import { expectNoA11yIssues } from "../a11y";
import { expect, main, test } from "../smoke";

for (const width of [600, 700, 768, 800]) {
  test(`protocols at ${width} px fits without a sideways scroll and keeps the availability control on screen`, async ({
    page,
  }, testInfo) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto("/settings/protocols");
    const select = main(page)
      .getByRole("combobox", { name: /^Availability for / })
      .first();
    await expect(select).toBeVisible({ timeout: 20_000 });

    const scroller = main(page)
      .locator('[data-pc-section="tablecontainer"]')
      .first();
    const { scrollWidth, clientWidth } = await scroller.evaluate((el) => ({
      scrollWidth: el.scrollWidth,
      clientWidth: el.clientWidth,
    }));
    expect(scrollWidth).toBeLessThanOrEqual(clientWidth + 1);
    const headers = main(page).getByRole("columnheader");
    const stacked =
      (await headers.filter({ hasText: /^Availability$/ }).count()) === 0;
    await expect(
      headers.filter({
        hasText: stacked ? /^Capabilities and availability$/ : /^Capabilities$/,
      }),
    ).toHaveCount(1);
    const rows = await main(page).locator("tbody tr").count();
    await expect(
      main(page).getByRole("combobox", { name: /^Availability for .+/ }),
    ).toHaveCount(rows);
    const box = await select.boundingBox();
    expect(box!.x + box!.width).toBeLessThanOrEqual(width);
    await page.screenshot({
      path: testInfo.outputPath(`protocols-${width}.png`),
    });
  });
}

test("the Marketplace search survives a tab round-trip and the Installed tab has no serious axe issues", async ({
  page,
}) => {
  await page.goto("/settings/protocols?tab=market");
  const search = main(page).getByRole("textbox", {
    name: "Search marketplace plugins",
  });
  const unavailable = main(page).getByText("Marketplace unavailable");
  await expect(search.or(unavailable)).toBeVisible({ timeout: 20_000 });
  if (await search.isVisible()) {
    await search.fill("postgres");
    await main(page)
      .getByRole("tab", { name: /Built-in/ })
      .click();
    await main(page)
      .getByRole("tab", { name: /Marketplace/ })
      .click();
    await expect(
      main(page).getByRole("textbox", { name: "Search marketplace plugins" }),
    ).toHaveValue("postgres");
    await expect(page).toHaveURL(/[?&]q=postgres/);
  }

  await main(page)
    .getByRole("tab", { name: /Installed plugins/ })
    .click();
  await expect(main(page).getByRole("tabpanel")).toBeVisible();
  await expectNoA11yIssues(page, "protocols installed tab");
});
