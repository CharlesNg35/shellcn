import { uniqueName } from "../fixtures";
import { newFolder, openFolder } from "./browser";
import { expect, main, test } from "../smoke";
import { zoom200, shot, expectToastClearsDock } from "../toast-band-helpers";

test.use({
  deviceScaleFactor: 2,
  permissions: ["clipboard-read", "clipboard-write"],
});

// 200% browser zoom of the usual 1440x900 window: half the CSS viewport at
// twice the device pixels, so bottom bars wrap and grow past one row. Set up
// at 100% first, as connecting needs the full-width shell.

test("toast band: the files Load more bar at 200% zoom stays clear", async ({
  page,
  connectLive,
}) => {
  await connectLive("sftp");
  await openFolder(page, "data");
  await openFolder(page, "many");
  const loadMore = main(page).getByRole("button", { name: "Load more" });
  await expect(loadMore).toBeVisible({ timeout: 30_000 });
  await zoom200(page);

  const dock = main(page).locator("[data-bottom-dock]").last();
  const height = (await dock.boundingBox())!.height;
  test
    .info()
    .annotations.push({ type: "status bar height", description: `${height}` });
  console.log(`TOAST-BAND status bar height=${height}`);

  await newFolder(page, uniqueName("toast-band"));
  const toast = page.locator(".shell-toast", { hasText: "Folder created." });
  await expect(toast).toBeVisible();
  await expect(loadMore).toBeVisible();
  await expectToastClearsDock(toast, dock);
  await shot(page, "files-load-more-200");
});

// The toaster's bottom offset against the top of the lowest visible docked
// bar, both measured from the viewport's bottom edge.
