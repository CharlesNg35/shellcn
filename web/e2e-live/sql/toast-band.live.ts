import {
  expandTree,
  expect,
  expectRow,
  grid,
  main,
  openTreeItem,
  test,
} from "../smoke";
import { zoom200, shot, expectToastClearsDock } from "../toast-band-helpers";

test.use({
  deviceScaleFactor: 2,
  permissions: ["clipboard-read", "clipboard-write"],
});

// 200% browser zoom of the usual 1440x900 window: half the CSS viewport at
// twice the device pixels, so bottom bars wrap and grow past one row. Set up
// at 100% first, as connecting needs the full-width shell.

test("toast band: a wrapped postgresql paginator at 200% zoom stays clear", async ({
  page,
  connectLive,
}) => {
  await connectLive("postgresql");
  await expandTree(page, ["Databases", "shop", "public"]);
  await openTreeItem(page, "customers");
  await expectRow(page, "user1@example.test");
  await zoom200(page);

  const dock = main(page).locator("[data-bottom-dock]").last();
  await expect(dock).toBeVisible();
  const height = (await dock.boundingBox())!.height;
  test
    .info()
    .annotations.push({ type: "paginator height", description: `${height}` });
  console.log(`TOAST-BAND paginator height=${height}`);

  await grid(page)
    .locator("tbody tr >> nth=0")
    .locator("td[data-col]")
    .first()
    .click();
  await page.keyboard.press("ControlOrMeta+c");
  const toast = page.locator(".shell-toast", { hasText: "Copied" });
  await expect(toast).toBeVisible();
  await expectToastClearsDock(toast, dock);
  await shot(page, "postgresql-paginator-200");
});
