import { expect, main, openTreeItem, test } from "../smoke";
import { shot, toasterClearance } from "../toast-band-helpers";

test.use({
  deviceScaleFactor: 2,
  permissions: ["clipboard-read", "clipboard-write"],
});

// 200% browser zoom of the usual 1440x900 window: half the CSS viewport at
// twice the device pixels, so bottom bars wrap and grow past one row. Set up
// at 100% first, as connecting needs the full-width shell.

test("toast band: a paginator that drops when the bottom dock collapses stays clear", async ({
  page,
  connectLive,
}) => {
  await connectLive("docker");
  await main(page)
    .getByRole("button", { name: /Docker shell/i })
    .first()
    .click();
  await page
    .getByRole("dialog", { name: "Docker shell" })
    .getByRole("button", { name: "Docker shell" })
    .click();
  const collapse = page.getByRole("button", { name: "Collapse dock" });
  await expect(collapse).toBeVisible({ timeout: 30_000 });
  await openTreeItem(page, "Containers");
  await expect(main(page).locator("tbody tr[data-rid]").first()).toBeVisible({
    timeout: 30_000,
  });

  // With the strip open the pager sits above it, clear of the toasts.
  const open = await toasterClearance(page);
  expect(open.dockTop).toBeGreaterThan(open.toaster);

  await collapse.click();
  await expect(page.getByRole("button", { name: "Expand dock" })).toBeVisible();
  await expect
    .poll(async () => {
      const c = await toasterClearance(page);
      return c.toaster - c.dockTop;
    })
    .toBeGreaterThanOrEqual(0);
  await shot(page, "dock-collapsed");

  await page.getByRole("button", { name: "Expand dock" }).click();
  await expect
    .poll(async () => (await toasterClearance(page)).toaster)
    .toBe(open.toaster);
});
