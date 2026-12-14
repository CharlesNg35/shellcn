import type { Page } from "@playwright/test";
import { docker, targetContainer } from "../docker";
import { killTarget, startTarget, waitHealthy } from "../faults";
import { uniqueName } from "../fixtures";
import { slow3g, throttle } from "../network";
import { expect, main, test } from "../smoke";
import { keepPreviewOpen, openFolder, uploadText } from "./browser";

test.beforeEach(({ page }) => keepPreviewOpen(page));

function sh(script: string): void {
  docker("exec", targetContainer("sftp"), "sh", "-c", script);
}

function row(page: Page, label: string) {
  return main(page).getByRole("row", { name: label, exact: true });
}

async function seed(page: Page, work: string): Promise<void> {
  const dir = `/home/tester/data/${work}`;
  sh(
    `mkdir -p ${dir}/alpha ${dir}/beta ${dir}/empty && for f in a b c d; do echo $f > ${dir}/$f.txt; done && echo x > ${dir}/alpha/inner.txt && chown -R tester ${dir}`,
  );
  await openFolder(page, "data");
  await openFolder(page, work);
}

test("files: the keyboard alone browses, selects and goes back up", async ({
  page,
  connectLive,
}) => {
  const work = uniqueName("keys");
  await connectLive("sftp");
  await seed(page, work);

  await row(page, "alpha").focus();
  await page.keyboard.press("ArrowDown");
  await expect(row(page, "beta")).toBeFocused();
  await page.keyboard.press("Home");
  await expect(row(page, "alpha")).toBeFocused();
  await page.keyboard.press("End");
  await expect(row(page, "d.txt")).toBeFocused();
  await page.keyboard.type("c");
  await expect(row(page, "c.txt")).toBeFocused();

  await page.keyboard.press(" ");
  await page.keyboard.press("Shift+ArrowUp");
  await page.keyboard.press("Shift+ArrowUp");
  await expect(
    main(page).getByRole("region", { name: "Selection actions" }),
  ).toContainText("3");
  await page.keyboard.press("ControlOrMeta+a");
  await expect(
    main(page).getByRole("region", { name: "Selection actions" }),
  ).toContainText("7");

  await row(page, "alpha").focus();
  await page.keyboard.press("Enter");
  await expect(row(page, "inner.txt")).toBeVisible();
  await expect(row(page, "inner.txt")).toBeFocused();
  await page.keyboard.press("Backspace");
  await expect(row(page, "alpha")).toBeFocused();
});

test("files: narrow panels fold sorting into a menu and the split remembers its width", async ({
  page,
  connectLive,
}) => {
  const work = uniqueName("layout");
  await connectLive("sftp");
  await seed(page, work);
  await row(page, "a.txt").click();

  // The list/preview splitter, inside the (single) pane's splitter.
  const gutter = main(page)
    .locator('[data-pc-section="gutter"]:visible')
    .last();
  const list = main(page)
    .locator('[data-pc-name="splitterpanel"]')
    .filter({ has: page.getByRole("grid", { name: "Files" }) })
    .last();
  const before = (await list.boundingBox())!.width;
  const box = (await gutter.boundingBox())!;
  await page.mouse.move(box.x + 2, box.y + box.height / 2);
  await page.mouse.down();
  await page.mouse.move(box.x + 200, box.y + box.height / 2, { steps: 8 });
  await page.mouse.up();
  const after = (await list.boundingBox())!.width;
  expect(after).toBeGreaterThan(before + 100);
  await page.reload();
  await main(page)
    .getByRole("button", { name: "Connect", exact: true })
    .click();
  await openFolder(page, "data");
  await openFolder(page, work);
  await row(page, "a.txt").click();
  expect(Math.abs((await list.boundingBox())!.width - after)).toBeLessThan(20);

  await page.setViewportSize({ width: 760, height: 900 });
  await expect(
    main(page).getByRole("combobox", { name: "Sort files by" }),
  ).toBeHidden();
  await main(page).getByRole("button", { name: "More file actions" }).click();
  await page.getByRole("menuitem", { name: "Size" }).click();
  await main(page).getByRole("button", { name: "More file actions" }).click();
  await page.getByRole("menuitem", { name: "Descending" }).click();
  await expect(
    main(page).locator('[role="row"][data-row]').first(),
  ).toContainText("empty");
  await expect(
    main(page).locator('[role="row"][data-row]').nth(3),
  ).toContainText("d.txt");

  await openFolder(page, "empty");
  await expect(main(page).getByText("Drop files here")).toBeVisible();
});

test("files: a double-clicked folder opens once and repeated uploads never duplicate", async ({
  page,
  connectLive,
  issues,
}) => {
  issues.allow(/status of 409 \(Conflict\)/);
  const work = uniqueName("spam");
  await connectLive("sftp");
  await seed(page, work);

  await row(page, "alpha").dblclick();
  await expect(row(page, "inner.txt")).toBeVisible();
  const crumbs = main(page).getByRole("navigation", { name: "Breadcrumb" });
  await expect(crumbs).toContainText(work);
  await expect(crumbs.getByText("alpha", { exact: true })).toHaveCount(1);

  await uploadText(page, "once.txt", "1");
  await expect(row(page, "once.txt")).toBeVisible();
  await uploadText(page, "once.txt", "1");
  const replace = page.getByRole("dialog", {
    name: /^Replace existing (files?|folders?|items?)\?$/,
  });
  await replace.getByRole("button", { name: "Skip" }).click();
  await expect(row(page, "once.txt")).toHaveCount(1);
});

test("files: a slow link still loads and a target that goes down fails with a retry", async ({
  page,
  connectLive,
  issues,
}) => {
  test.setTimeout(240_000);
  issues.allow(/status of 5\d\d/);
  const work = uniqueName("slow");
  await connectLive("sftp");
  await seed(page, work);

  const restore = await throttle(page, slow3g);
  await main(page).getByRole("button", { name: "Refresh folder" }).click();
  await expect(row(page, "alpha")).toBeVisible({ timeout: 30_000 });
  await restore();

  killTarget("sftp");
  try {
    await row(page, "beta").click();
    await expect(
      main(page).getByRole("button", { name: /retry/i }).first(),
    ).toBeVisible({ timeout: 90_000 });
  } finally {
    startTarget("sftp");
    await waitHealthy("sftp");
  }
  await expect(async () => {
    const retry = main(page).getByRole("button", { name: /retry/i }).first();
    if (await retry.isVisible()) await retry.click();
    await expect(row(page, "beta")).toBeVisible({ timeout: 5_000 });
  }).toPass({ timeout: 90_000 });
  await row(page, "beta").click();
  await expect(main(page).getByText("This folder is empty.")).toBeVisible();
});
