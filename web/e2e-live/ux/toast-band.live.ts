import { mkdirSync } from "node:fs";
import { resolve } from "node:path";
import type { Locator, Page } from "@playwright/test";
import { live } from "../env";
import { uniqueName } from "../fixtures";
import { newFolder, openFolder } from "../files/browser";
import {
  expandTree,
  expect,
  expectRow,
  grid,
  main,
  openTreeItem,
  test,
} from "../smoke";

test.use({
  deviceScaleFactor: 2,
  permissions: ["clipboard-read", "clipboard-write"],
});

// 200% browser zoom of the usual 1440x900 window: half the CSS viewport at
// twice the device pixels, so bottom bars wrap and grow past one row. Set up
// at 100% first, as connecting needs the full-width shell.
async function zoom200(page: Page): Promise<void> {
  await page.setViewportSize({ width: 720, height: 450 });
}

const shots =
  process.env.LIVE_SCREENS_DIR ?? resolve(live.root, "tmp/screens/live");

async function shot(page: Page, name: string): Promise<void> {
  if (process.env.LIVE_SCREENS === "0") return;
  mkdirSync(shots, { recursive: true });
  await page.screenshot({ path: resolve(shots, `toast-band-${name}.png`) });
}

// A hovered toast pauses; it must still end above the docked bar's top edge.
async function expectToastClearsDock(toast: Locator, dock: Locator) {
  await toast.hover();
  await expect
    .poll(async () => {
      const t = await toast.boundingBox();
      const d = await dock.boundingBox();
      return t && d ? Math.floor(d.y - (t.y + t.height)) : -1;
    })
    .toBeGreaterThanOrEqual(0);
}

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

// The shell dock, opened from the connection header; the strip carries the
// collapse toggle in either state.
async function openShellDock(page: Page): Promise<Locator> {
  await main(page)
    .getByRole("button", { name: /Docker shell/i })
    .first()
    .click();
  await page
    .getByRole("dialog", { name: "Docker shell" })
    .getByRole("button", { name: "Docker shell" })
    .click();
  const dock = page.locator("[data-bottom-dock]").filter({
    has: page.getByRole("button", { name: /^(Collapse|Expand) dock$/ }),
  });
  await expect(dock).toBeVisible({ timeout: 30_000 });
  return dock;
}

// The toaster's bottom offset against the top of the lowest visible docked
// bar, both measured from the viewport's bottom edge.
async function toasterClearance(page: Page) {
  return page.evaluate(() => {
    const toaster = document.querySelector<HTMLElement>(".shell-toaster")!;
    const dock = [
      ...document.querySelectorAll<HTMLElement>("main [data-bottom-dock]"),
    ]
      .filter((e) => e.getBoundingClientRect().height)
      .pop()!;
    return {
      toaster: parseFloat(getComputedStyle(toaster).bottom),
      dockTop: Math.round(
        window.innerHeight - dock.getBoundingClientRect().top,
      ),
    };
  });
}

test("toast band: a paginator that drops when the bottom dock collapses stays clear", async ({
  page,
  connectLive,
}) => {
  await connectLive("docker");
  await openShellDock(page);
  const collapse = page.getByRole("button", { name: "Collapse dock" });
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

test("toast band: an open bottom dock keeps its tab strip clear", async ({
  page,
  connectLive,
}) => {
  await connectLive("docker");
  await openTreeItem(page, "Images");
  await expectRow(page, "alpine");
  const dock = await openShellDock(page);

  // A click opens the image; focus the cell to copy it instead.
  const cell = grid(page)
    .locator("tbody tr >> nth=0")
    .locator("td[data-col]")
    .first();
  await cell.focus();
  await page.keyboard.press("ControlOrMeta+c");
  const toast = page.locator(".shell-toast", { hasText: "Copied" });
  await expect(toast).toBeVisible();
  await expectToastClearsDock(toast, dock);
  // The grid's pager rests on the dock and stays clear as well.
  const pager = page.locator("[data-bottom-dock]").first();
  await expect(pager).toBeVisible();
  await expectToastClearsDock(toast, pager);
  await shot(page, "docker-open-dock");

  await page.mouse.move(0, 0);
  await expect(toast).toHaveCount(0, { timeout: 15_000 });
  await page.getByRole("button", { name: "Collapse dock" }).click();
  await cell.focus();
  await page.keyboard.press("ControlOrMeta+c");
  await expect(toast).toBeVisible();
  await expectToastClearsDock(toast, dock);
  await shot(page, "docker-collapsed-dock");
});
