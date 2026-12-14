import { snap } from "../snap";
import { expect, main, test } from "../smoke";

test("metrics gauge: arcs are strokes and the value reads in both themes", async ({
  page,
  connectLive,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await connectLive("mongodb");
  // The arcs are drawn before the first sample arrives, so this does not wait
  // for one.
  const gauge = main(page)
    .getByRole("slider", { name: /^Connections: / })
    .first();
  await expect(gauge).toBeVisible({ timeout: 30_000 });
  const arcs = gauge.locator("path");
  await expect(arcs).toHaveCount(2);
  for (const dark of [false, true]) {
    await page.evaluate(
      (d) => document.documentElement.classList.toggle("dark", d),
      dark,
    );
    const fills = await arcs.evaluateAll((els) =>
      els.map((el) => getComputedStyle(el).fill),
    );
    expect(fills).toEqual(["none", "none"]);
    const range = await arcs
      .first()
      .evaluate((el) => getComputedStyle(el).stroke);
    expect(range).not.toBe("none");
  }
  await page.evaluate(() => document.documentElement.classList.remove("dark"));
  await gauge.scrollIntoViewIfNeeded();
  await snap(page, "mongodb-traffic-gauge");
});
