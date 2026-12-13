import { expectNoA11yIssues } from "../a11y";
import { borderContrast } from "../contrast";
import { uniqueName } from "../fixtures";
import { newFolder } from "../files/browser";
import { liveShot } from "../screens";
import { expect, main, test } from "../smoke";
import { createOperator, signIn } from "../users";

test("a new user's protocol tiles are named by their visible text", async ({
  page,
  browser,
}) => {
  await page.goto("/");
  const password = "names-and-borders-1";
  const user = await createOperator(page, password);
  const fresh = await signIn(browser, user.username, password);
  try {
    const tiles = fresh.page
      .getByRole("list", { name: "Start with a protocol" })
      .getByRole("button");
    await expect(tiles.first()).toBeVisible();
    for (const tile of await tiles.all()) {
      const text = (await tile.innerText()).replace(/\s+/g, " ").trim();
      await expect(tile).toHaveAccessibleName(text);
    }
    await expectNoA11yIssues(fresh.page, "home empty state");
    await liveShot(fresh.page, "home-protocol-tiles");
  } finally {
    await fresh.context.close();
  }
});

test("a file's context menu names each item with its shortcut, and checkboxes keep 3:1", async ({
  page,
  connectLive,
}) => {
  await connectLive("ssh");
  await main(page).getByRole("tab", { name: "Files" }).click();
  const folder = uniqueName("names");
  await newFolder(page, folder);
  const row = main(page).getByRole("row", { name: folder, exact: true });

  const box = row.locator('[data-pc-name="checkbox"] [data-pc-section="box"]');
  if (await box.count()) {
    expect(await borderContrast(box.first())).toBeGreaterThanOrEqual(3);
  }

  const openMenu = async () => {
    await page.keyboard.press("Escape");
    await row.click({ button: "right" });
    await expect(
      page.getByRole("menuitem", { name: /^Rename ?, F2$/ }),
    ).toBeVisible();
  };
  await openMenu();
  await expectNoA11yIssues(page, "file context menu", {
    include: '[data-pc-name="contextmenu"]',
  });
  await liveShot(page, "files-context-menu", openMenu);
});
