import { expect, expectRow, grid, main, openTreeItem, test } from "../smoke";
import {
  record,
  settled,
  timed,
  domNodes,
  axe,
  shots,
} from "../detail-pages-helpers";

test("docker container detail", async ({ page, connectLive }) => {
  test.setTimeout(240_000);
  await connectLive("docker");
  await openTreeItem(page, "Containers");
  await expectRow(page, "live-logger");
  const open = await timed(async () => {
    await grid(page)
      .getByRole("row")
      .filter({ hasText: "live-logger" })
      .first()
      .click();
    await expect(
      main(page).getByRole("tab", { name: "Overview" }),
    ).toBeVisible();
    await settled(main(page));
  });
  record({
    page: "docker-container",
    openMs: open,
    domNodes: await domNodes(main(page)),
    a11y: await axe(page, "main"),
  });
  await shots(page, "docker-container");
  // An image reference stays on one line when the pane has room for it.
  const image = main(page)
    .locator("[data-field]")
    .filter({ hasText: "Image" })
    .first()
    .getByRole("button", { name: /^Open / });
  // Count rendered line boxes of the reference text itself.
  const lines = await image.evaluate((el) => {
    const range = document.createRange();
    range.selectNodeContents(el.querySelector("span")!);
    return new Set([...range.getClientRects()].map((r) => Math.round(r.top)))
      .size;
  });
  expect(lines).toBe(1);
});
