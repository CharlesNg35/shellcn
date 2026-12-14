import { createHash, randomBytes } from "node:crypto";
import { writeFileSync } from "node:fs";
import type { Page } from "@playwright/test";
import { docker, targetContainer } from "../docker";
import { megabytes } from "../heap";
import { report } from "../result-grid-perf-helpers";
import { probeServer } from "../server";
import { uniqueName } from "../fixtures";
import { expect, main, test } from "../smoke";
import { keepPreviewOpen, newFolder, openFolder } from "./browser";

test.beforeEach(({ page }) => keepPreviewOpen(page));

const data = "/home/tester/data";
const work = uniqueName("integrity");
const root = `${data}/${work}`;

function sftp(script: string): string {
  return docker("exec", targetContainer("sftp"), "sh", "-c", script);
}

function sha256(file: string): string {
  return sftp(`sha256sum '${file}' | cut -d' ' -f1`);
}

async function openWork(
  page: Page,
  connectLive: (p: "sftp") => Promise<unknown>,
): Promise<void> {
  await connectLive("sftp");
  await openFolder(page, "data");
  await openFolder(page, work);
}

async function recordServerMemory(label: string): Promise<void> {
  const server = await probeServer();
  test.info().annotations.push({
    type: "server-memory",
    description: `${label}: rss ${megabytes(server.rssBytes)} MB, peak ${megabytes(server.peakRssBytes)} MB`,
  });
}

test.beforeAll(() => {
  // A multi-byte character straddles the 1 MiB preview cut.
  sftp(
    `mkdir -p ${root} && cd ${root} && { printf x; yes é | head -n 1000000 | tr -d '\\n'; } > big.log && printf 'hello\\n' > small.txt && chown -R 1000:1000 ${root}`,
  );
});

test.afterAll(() => {
  sftp(`rm -rf ${root}`);
});

test("a truncated text preview is read-only and never saved back", async ({
  page,
  connectLive,
}) => {
  const before = sha256(`${root}/big.log`);
  await openWork(page, connectLive);
  await main(page).getByRole("row", { name: "big.log", exact: true }).click();

  await expect(page.getByText(/too large to edit inline/)).toBeVisible();
  await expect(
    page.getByText(/Showing the first 1024\.0 KiB of 1\.9 MiB/),
  ).toBeVisible();
  await expect(page.getByRole("button", { name: "Save" })).toHaveCount(0);
  await expect(
    page.getByRole("link", { name: "Download full file" }),
  ).toBeVisible();
  expect(sha256(`${root}/big.log`)).toBe(before);
});

test("a small text file still edits and saves in place", async ({
  page,
  connectLive,
}) => {
  await openWork(page, connectLive);
  await main(page).getByRole("row", { name: "small.txt", exact: true }).click();
  await main(page).locator(".cm-content").first().click();
  await page.keyboard.press("Control+Home");
  await page.keyboard.press("End");
  await page.keyboard.type(" edited");
  await page.getByRole("button", { name: "Save" }).click();
  await expect(page.getByText("Saved.")).toBeVisible();
  expect(sftp(`cat ${root}/small.txt`)).toContain("hello edited");
});

test("a folder reached through a symlink opens like a folder", async ({
  page,
  connectLive,
}) => {
  await connectLive("sftp");
  await openFolder(page, "data");
  await openFolder(page, "link-to-nested");
  await expect(
    main(page).getByRole("row", { name: "level-1", exact: true }),
  ).toBeVisible();
});

test("a cancelled upload writes nothing", async ({ page, connectLive }) => {
  await openWork(page, connectLive);
  const cdp = await page.context().newCDPSession(page);
  await cdp.send("Network.enable");
  await cdp.send("Network.emulateNetworkConditions", {
    offline: false,
    latency: 0,
    downloadThroughput: -1,
    uploadThroughput: 256 * 1024,
  });
  await main(page)
    .locator('input[type="file"]')
    .setInputFiles({
      name: "cancel.bin",
      mimeType: "application/octet-stream",
      buffer: Buffer.alloc(8 << 20, 1),
    });
  await page.getByRole("button", { name: "Cancel upload" }).click();
  await expect(
    page.getByText("Upload cancelled. Nothing was written."),
  ).toBeVisible();
  await expect
    .poll(() => sftp(`ls -a ${root}`), { timeout: 5_000 })
    .not.toContain("cancel.bin");
});

test("a 50 MB upload streams through and lands byte-for-byte", async ({
  page,
  connectLive,
}) => {
  const body = randomBytes(50 << 20);
  const file = test.info().outputPath("upload.bin");
  writeFileSync(file, body);
  await recordServerMemory("before 50 MB upload");
  await openWork(page, connectLive);
  await main(page).locator('input[type="file"]').setInputFiles(file);
  await expect(page.getByText("Uploaded 1 file.")).toBeVisible({
    timeout: 90_000,
  });
  await recordServerMemory("after 50 MB upload");
  expect(sha256(`${root}/upload.bin`)).toBe(
    createHash("sha256").update(body).digest("hex"),
  );
});

test("a 20,000-entry folder opens on its first page", async ({
  page,
  connectLive,
}) => {
  await recordServerMemory("before 20k listing");
  await connectLive("sftp");
  await openFolder(page, "data");
  const firstPaint = Date.now();
  await openFolder(page, "many");
  await expect(
    main(page).getByRole("row", { name: "file-00001.txt", exact: true }),
  ).toBeVisible({ timeout: 30_000 });
  const firstMs = Date.now() - firstPaint;
  await expect(page.getByRole("button", { name: "Load more" })).toBeVisible();
  await recordServerMemory("after 20k listing");

  // Later pages come from the listing the first page read, not a new read of
  // all 20,000 entries each.
  const timings: number[] = [];
  for (let i = 0; i < 5; i++) {
    const started = Date.now();
    const answered = page.waitForResponse(
      (r) => r.url().includes(".list") && r.url().includes("cursor="),
    );
    await page.getByRole("button", { name: "Load more" }).click();
    await answered;
    timings.push(Date.now() - started);
    await expect(page.getByRole("button", { name: "Load more" })).toBeEnabled();
  }
  report("20k first page, then Load more (ms)", [firstMs, ...timings]);
  await expect(
    main(page).getByText("Showing 3000 items (+more)"),
  ).toBeVisible();
});

test("a refresh after an operation keeps the pages Load more showed", async ({
  page,
  connectLive,
}) => {
  sftp(
    `mkdir -p ${root}/paged && cd ${root}/paged && seq -w 1 1200 | sed 's/$/.txt/' | xargs touch && chown -R 1000:1000 ${root}/paged`,
  );
  await openWork(page, connectLive);
  await openFolder(page, "paged");
  const count = main(page).getByText(/^Showing \d+ items \(\+more\)$/);
  await expect(count).toHaveText("Showing 500 items (+more)");
  await page.getByRole("button", { name: "Load more" }).click();
  await expect(count).toHaveText("Showing 1000 items (+more)");

  await newFolder(page, "aaa-new");

  await expect(count).toHaveText("Showing 1000 items (+more)");

  // Saving a file from the second page keeps the pages, the filter and the
  // open preview.
  const filter = main(page).getByRole("searchbox", { name: "Filter files" });
  await filter.fill("0800");
  await main(page).getByRole("row", { name: "0800.txt", exact: true }).click();
  await main(page).locator(".cm-content").first().click();
  await page.keyboard.type("saved");
  await page.getByRole("button", { name: "Save" }).click();
  await expect(page.getByText("Saved.")).toBeVisible();
  expect(sftp(`cat ${root}/paged/0800.txt`)).toBe("saved");
  await expect(count).toHaveText("Showing 1000 items (+more)");
  await expect(filter).toHaveValue("0800");
  await expect(main(page).locator(".cm-content").first()).toHaveText("saved");
  await filter.fill("");

  await expect(page.getByRole("button", { name: "Load more" })).toBeVisible();
  await page.getByRole("button", { name: "Load more" }).click();
  await expect(
    main(page).getByText("1201 items", { exact: true }),
  ).toBeVisible();
});
