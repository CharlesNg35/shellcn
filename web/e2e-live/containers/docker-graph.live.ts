import { expect, expectRow, main, openTreeItem, test } from "../smoke";

test("docker network topology: links containers to their networks", async ({
  page,
  connectLive,
}) => {
  await connectLive("docker");
  await openTreeItem(page, "Networks");
  await expectRow(page, "live-net");
  await main(page)
    .getByRole("row")
    .filter({ hasText: "live-net" })
    .first()
    .click();
  await main(page)
    .getByRole("tab", { name: /Topology/ })
    .click();

  const logger = main(page).locator(".vue-flow__node", {
    hasText: "live-logger",
  });
  const net = main(page).locator(".vue-flow__node", { hasText: /^live-net$/ });
  await expect(logger).toBeVisible({ timeout: 60_000 });
  await expect(net).toBeVisible();

  const [a, b] = await Promise.all([logger.boundingBox(), net.boundingBox()]);
  expect(a && b && a.x + a.width <= b.x).toBe(true);

  // Hover dims the unrelated nodes by their box, not their opacity, so
  // their labels stay legible; the hovered node's links keep theirs.
  await logger.hover();
  const dimmed = main(page).locator(".vue-flow__node", { hasText: "host" });
  const border = (el: Element) => getComputedStyle(el).borderTopColor;
  await expect.poll(() => dimmed.evaluate(border)).toBe("rgba(0, 0, 0, 0)");
  expect(await net.evaluate(border)).not.toBe("rgba(0, 0, 0, 0)");
  expect(
    await dimmed.evaluate((el) => Number(getComputedStyle(el).opacity)),
  ).toBe(1);
  await expect(dimmed).toBeVisible();
});
