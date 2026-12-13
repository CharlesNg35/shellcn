import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import type { Page } from "@playwright/test";
import { docker, targetContainer } from "../docker";
import { uniqueName } from "../fixtures";
import { startPerf } from "../perf";
import { snap } from "../snap";
import { expect, main, test } from "../smoke";
import { openFolder } from "./browser";

function sh(script: string): string {
  return docker("exec", targetContainer("sftp"), "sh", "-c", script);
}

function row(page: Page, label: string) {
  return main(page).getByRole("button", { name: label, exact: true });
}

// A toast is up and hovered (which pauses it) while the user reaches for a
// tray button: it must sit above the tray, never over it.
async function expectToastClearOfTray(page: Page, text: string): Promise<void> {
  const toast = page.locator(".shell-toast", { hasText: text }).last();
  await expect(toast).toBeVisible();
  await toast.hover();
  await expect
    .poll(async () => {
      const t = await toast.boundingBox();
      const r = await tray(page).boundingBox();
      return t && r ? Math.round(r.y - (t.y + t.height)) : -1;
    })
    .toBeGreaterThanOrEqual(0);
}

function tray(page: Page) {
  return main(page).getByRole("region", { name: "Transfers" });
}

async function openWork(page: Page, work: string): Promise<string> {
  const dir = `/home/tester/data/${work}`;
  sh(`mkdir -p ${dir} && chown tester ${dir}`);
  await openFolder(page, "data");
  await openFolder(page, work);
  return dir;
}

async function slowUploads(page: Page): Promise<void> {
  const cdp = await page.context().newCDPSession(page);
  await cdp.send("Network.enable");
  await cdp.send("Network.emulateNetworkConditions", {
    offline: false,
    latency: 0,
    downloadThroughput: -1,
    uploadThroughput: 512 * 1024,
  });
}

test("transfers: several files upload with their own progress, cancel and retry", async ({
  page,
  connectLive,
}) => {
  await connectLive("sftp");
  const dir = await openWork(page, uniqueName("queue"));
  await slowUploads(page);

  await main(page)
    .locator('input[type="file"]')
    .setInputFiles([
      {
        name: "one.bin",
        mimeType: "application/octet-stream",
        buffer: Buffer.alloc(2 << 20, 1),
      },
      {
        name: "two.bin",
        mimeType: "application/octet-stream",
        buffer: Buffer.alloc(2 << 20, 2),
      },
      {
        name: "three.bin",
        mimeType: "application/octet-stream",
        buffer: Buffer.alloc(2 << 20, 3),
      },
      {
        name: "four.bin",
        mimeType: "application/octet-stream",
        buffer: Buffer.alloc(64, 4),
      },
    ]);
  await expect(tray(page)).toContainText("in progress");
  await expect(tray(page)).toContainText("1 waiting");
  await expect(tray(page).getByRole("progressbar")).toHaveCount(4);
  await snap(page, "queue running");

  await tray(page)
    .getByRole("button", { name: "Cancel upload of two.bin" })
    .click();
  await expect(tray(page)).toContainText("Cancelled");
  await expect(tray(page)).toContainText("3 done", { timeout: 60_000 });
  await expectToastClearOfTray(page, "Uploaded 3 files.");
  expect(sh(`ls ${dir}`).split("\n").filter(Boolean).sort()).toEqual([
    "four.bin",
    "one.bin",
    "three.bin",
  ]);

  await tray(page)
    .getByRole("button", { name: "Retry upload of two.bin" })
    .click();
  await expect(row(page, "Select two.bin")).toBeVisible({ timeout: 60_000 });
  expect(sh(`stat -c %s ${dir}/two.bin`).trim()).toBe(String(2 << 20));
});

test("transfers: the queue keeps going when the user switches away", async ({
  page,
  connectLive,
}) => {
  const conn = await connectLive("sftp");
  const dir = await openWork(page, uniqueName("away"));
  await slowUploads(page);
  await main(page)
    .locator('input[type="file"]')
    .setInputFiles({
      name: "long.bin",
      mimeType: "application/octet-stream",
      buffer: Buffer.alloc(3 << 20, 7),
    });
  await expect(tray(page)).toContainText("in progress");
  await page.getByRole("link", { name: "Settings" }).click();
  await expect(tray(page)).toBeHidden();
  await expect
    .poll(() => sh(`stat -c %s ${dir}/long.bin 2>/dev/null || true`).trim(), {
      timeout: 60_000,
    })
    .toBe(String(3 << 20));
  await page
    .getByRole("button", { name: new RegExp(conn.name) })
    .first()
    .click();
  await expect(tray(page)).toContainText("1 done");
});

test("transfers: a dropped folder keeps its tree, empty folders included", async ({
  page,
  connectLive,
}) => {
  const local = test.info().outputPath("album");
  mkdirSync(join(local, "2024", "summer"), { recursive: true });
  mkdirSync(join(local, "empty"), { recursive: true });
  writeFileSync(join(local, "cover.txt"), "cover");
  writeFileSync(join(local, "2024", "summer", "beach.txt"), "sand");
  await connectLive("sftp");
  const dir = await openWork(page, uniqueName("folder"));

  const chooser = page.waitForEvent("filechooser");
  await main(page).getByRole("button", { name: "Upload folder" }).click();
  await (await chooser).setFiles(local);
  await expect(page.getByText("Uploaded 2 files.").last()).toBeVisible({
    timeout: 30_000,
  });
  await expect(row(page, "Open album")).toBeVisible();
  expect(sh(`cat ${dir}/album/2024/summer/beach.txt`)).toBe("sand");
  expect(sh(`cat ${dir}/album/cover.txt`)).toBe("cover");
  await expect(tray(page)).toContainText("album/2024/summer/beach.txt");
});

test("transfers: a download shows its progress and saves the exact bytes", async ({
  page,
  connectLive,
}) => {
  await connectLive("sftp");
  const dir = await openWork(page, uniqueName("down"));
  sh(`head -c 3145728 /dev/urandom > ${dir}/blob.bin`);
  const expected = sh(`sha256sum ${dir}/blob.bin`).split(" ")[0];
  await main(page).getByRole("button", { name: "Refresh folder" }).click();
  await row(page, "Select blob.bin").click();

  const download = page.waitForEvent("download");
  await main(page)
    .getByRole("button", { name: "Download selected file" })
    .click();
  const file = await (await download).path();
  await expect(tray(page)).toContainText("blob.bin");
  await expect(tray(page)).toContainText("3.0 MiB");
  const { createHash } = await import("node:crypto");
  expect(createHash("sha256").update(readFileSync(file)).digest("hex")).toBe(
    expected,
  );
});

test("files: recursive search finds names in subfolders and shows a hit in place", async ({
  page,
  connectLive,
}) => {
  await connectLive("sftp");
  const work = uniqueName("find");
  const dir = await openWork(page, work);
  sh(
    `mkdir -p ${dir}/a/b/c ${dir}/'odd $(name)' && echo 1 > ${dir}/a/b/c/Target.conf && echo 2 > ${dir}/'odd $(name)'/target.txt && echo 3 > ${dir}/other.txt && chown -R tester ${dir}`,
  );
  await main(page).getByRole("button", { name: "Refresh folder" }).click();

  await main(page)
    .getByRole("searchbox", { name: "Filter files" })
    .fill("target");
  await page.keyboard.press("Enter");
  const results = main(page).getByRole("region", { name: "Search results" });
  await expect(results).toContainText("2 matches for “target”");
  await expect(results).toContainText("in a/b/c");
  await expect(results).toContainText("in odd $(name)");
  await snap(page, "search results");

  await results
    .getByRole("button", { name: `Show /data/${work}/a/b/c/Target.conf` })
    .click();
  await expect(results).toBeHidden();
  await expect(
    main(page).getByRole("navigation", { name: "Breadcrumb" }),
  ).toContainText("c");
  await expect(row(page, "Select Target.conf")).toHaveAttribute(
    "aria-current",
    "true",
  );
});

test("files: hidden files, sortable columns and a typed path", async ({
  page,
  connectLive,
}) => {
  await connectLive("sftp");
  const view = uniqueName("view");
  const dir = await openWork(page, view);
  sh(
    `mkdir -p ${dir}/deep/er && echo x > ${dir}/.secret && echo aa > ${dir}/file2.txt && echo a > ${dir}/file10.txt && chown -R tester ${dir}`,
  );
  await main(page).getByRole("button", { name: "Refresh folder" }).click();

  await expect(row(page, "Select file2.txt")).toBeVisible();
  await expect(row(page, "Select .secret")).toHaveCount(0);
  await expect(main(page).getByText("1 hidden")).toBeVisible();
  await main(page).getByRole("button", { name: "Show hidden files" }).click();
  await expect(row(page, "Select .secret")).toBeVisible();

  const order = () =>
    main(page)
      .locator("button[data-row]")
      .evaluateAll((els) => els.map((e) => e.getAttribute("aria-label")));
  expect(await order()).toEqual([
    "Open deep",
    "Select .secret",
    "Select file2.txt",
    "Select file10.txt",
  ]);
  await main(page).getByRole("button", { name: "Sort by size" }).click();
  expect((await order()).slice(1)).toEqual([
    "Select file2.txt",
    "Select file10.txt",
    "Select .secret",
  ]);
  // The fixture chroots SFTP, so the account files are out of reach and the
  // owner falls back to its id; shell/ssh.live.ts covers named owners.
  await expect(
    main(page)
      .getByText(/^1000:/)
      .first(),
  ).toBeVisible();
  await expect(main(page).getByText(/^-rw/).first()).toBeVisible();
  await snap(page, "columns and hidden");

  await row(page, "Select file2.txt").focus();
  await page.keyboard.press("ControlOrMeta+l");
  const path = main(page).getByRole("textbox", { name: "Folder path" });
  await expect(path).toBeFocused();
  await path.fill(`/data/${view}/deep/er`);
  await page.keyboard.press("Enter");
  await expect(
    main(page).getByRole("navigation", { name: "Breadcrumb" }),
  ).toContainText("er");
  await main(page).getByRole("button", { name: "Hide hidden files" }).click();
  await expect(
    main(page).getByRole("button", { name: "Show hidden files" }),
  ).toBeVisible();
});

test("files: a 5000-entry folder sorts and filters without jank", async ({
  page,
  connectLive,
}) => {
  await connectLive("sftp");
  const dir = await openWork(page, uniqueName("big"));
  sh(
    `cd ${dir} && i=0; while [ $i -lt 5000 ]; do : > f$i.txt; i=$((i+1)); done; chown -R tester ${dir}`,
  );
  const started = Date.now();
  await main(page).getByRole("button", { name: "Refresh folder" }).click();
  await expect(
    main(page).getByText(/5000 items|Showing 500 items/),
  ).toBeVisible();
  const firstPaint = Date.now() - started;
  const total = main(page).getByText("5000 items", { exact: true });
  await expect(async () => {
    const more = main(page).getByRole("button", { name: "Load more" });
    if (await more.isEnabled().catch(() => false)) await more.click();
    await expect(total).toBeVisible({ timeout: 1_000 });
  }).toPass({ timeout: 60_000 });
  const stop = await startPerf(page);
  await main(page).getByRole("button", { name: "Sort by size" }).click();
  await main(page).getByRole("button", { name: "Sort by modified" }).click();
  await main(page).getByRole("button", { name: "Sort by name" }).click();
  await main(page)
    .getByRole("searchbox", { name: "Filter files" })
    .fill("f4999");
  await expect(row(page, "Select f4999.txt")).toBeVisible();
  const perf = await stop();
  test.info().annotations.push({
    type: "perf",
    description: JSON.stringify({ firstPaint, ...perf }),
  });
  expect(perf.blockingMs).toBeLessThan(1500);
});

async function tabTo(page: Page, name: RegExp, max = 40): Promise<void> {
  for (let i = 0; i < max; i++) {
    await page.keyboard.press("Tab");
    const label = await page.evaluate(() => {
      const el = document.activeElement;
      return el?.getAttribute("aria-label") ?? el?.textContent?.trim() ?? "";
    });
    if (name.test(label)) return;
  }
  throw new Error(`Tab never reached ${name}`);
}

test("files: sort, typed path and recursive search work from the keyboard alone", async ({
  page,
  connectLive,
}) => {
  await connectLive("sftp");
  const view = uniqueName("keys");
  const dir = await openWork(page, view);
  sh(
    `mkdir -p ${dir}/sub && echo aa > ${dir}/b.txt && echo a > ${dir}/a.txt && echo z > ${dir}/sub/needle.txt && chown -R tester ${dir}`,
  );
  await main(page).getByRole("button", { name: "Refresh folder" }).focus();
  await page.keyboard.press("Enter");
  await expect(row(page, "Select a.txt")).toBeVisible();

  await tabTo(page, /^Sort by size/);
  await page.keyboard.press("Enter");
  const first = main(page).locator("button[data-row]").nth(1);
  await expect(first).toHaveAttribute("aria-label", "Select b.txt");
  await page.keyboard.press("Enter");
  await expect(first).toHaveAttribute("aria-label", "Select a.txt");

  // The list is one tab stop; arrows move between rows.
  await tabTo(page, /^(Open|Select) /);
  await page.keyboard.press("ArrowDown");
  await expect(row(page, "Select a.txt")).toBeFocused();
  await page.keyboard.press("Shift+F10");
  const rowMenu = page.locator('[data-test="grid-row-menu"]');
  await expect(rowMenu.getByText("Copy path")).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(rowMenu).toBeHidden();
  await expect(row(page, "Select a.txt")).toBeFocused();

  await page.keyboard.press("ControlOrMeta+l");
  const path = main(page).getByRole("textbox", { name: "Folder path" });
  await expect(path).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(path).toHaveCount(0);

  await main(page).getByRole("searchbox", { name: "Filter files" }).focus();
  await page.keyboard.insertText("needle");
  await page.keyboard.press("Enter");
  await expect(main(page).getByText(/1 match/)).toBeVisible();
  await tabTo(page, /needle\.txt/);
  await page.keyboard.press("Enter");
  await expect(
    main(page).getByRole("navigation", { name: "Breadcrumb" }),
  ).toContainText("sub");
  await snap(page, "keyboard only");
});
