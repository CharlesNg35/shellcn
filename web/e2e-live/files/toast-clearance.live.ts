import { uniqueName } from "../fixtures";
import { expect, main, test } from "../smoke";
import { newFolder, openFolder } from "./browser";

// The app shell keeps every page's bottom row (pagers, status bars, panel
// footers) clear of toasts, so a hovered, paused toast never hides a control
// such as the file list's "Load more".
test("toasts stay above the bottom row of the open panel", async ({
  page,
  connectLive,
}) => {
  await connectLive("sftp");
  await openFolder(page, "data");
  await newFolder(page, uniqueName("toast"));

  const toast = page.locator(".shell-toast", { hasText: "Folder created." });
  await expect(toast).toBeVisible();
  await toast.hover();
  await expect
    .poll(async () => {
      const t = await toast.boundingBox();
      const m = await main(page).boundingBox();
      return t && m ? Math.round(m.y + m.height - 48 - (t.y + t.height)) : -1;
    })
    .toBeGreaterThanOrEqual(0);
});
