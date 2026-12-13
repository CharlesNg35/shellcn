import { appendFileSync, mkdirSync } from "node:fs";
import { join } from "node:path";
import type { Page } from "@playwright/test";
import { docker, targetContainer } from "../docker";
import { uniqueName } from "../fixtures";
import { heapUsedAfterGC } from "../lifecycle-helpers";
import { perfSpec, startPerf, startProfile } from "../perf";
import { expect, main, test } from "../smoke";
import { keepPreviewOpen, openFolder } from "./browser";

perfSpec();

test.beforeEach(({ page }) => keepPreviewOpen(page));

// Measures the file browser the way a user meets it: open a big folder, scroll
// it, and come back to it many times. Numbers go to tmp/perf so a change can
// be compared before and after (PERF_LABEL names the run).

function sh(script: string): string {
  return docker("exec", targetContainer("sftp"), "sh", "-c", script);
}

function record(name: string, data: Record<string, unknown>): void {
  test
    .info()
    .annotations.push({ type: "perf", description: JSON.stringify(data) });
  const root = process.env.LIVE_ROOT;
  if (!root) return;
  const dir = join(root, "tmp", "perf");
  mkdirSync(dir, { recursive: true });
  const label = process.env.PERF_LABEL ?? "run";
  appendFileSync(
    join(dir, `files-${label}.jsonl`),
    `${JSON.stringify({ name, at: new Date().toISOString(), ...data })}\n`,
  );
}

function seed(dir: string, count: number): void {
  sh(
    `mkdir -p ${dir} && cd ${dir} && seq 0 ${count - 1} | sed 's/^/f/;s/$/.txt/' | xargs touch && chown -R tester ${dir}`,
  );
}

function countApi(page: Page): () => number {
  let n = 0;
  const on = (req: { url(): string }) => {
    if (req.url().includes("/api/")) n += 1;
  };
  page.on("request", on);
  return () => {
    page.off("request", on);
    return n;
  };
}

async function scrollList(page: Page, steps: number): Promise<void> {
  const list = main(page).locator('[data-pc-name="virtualscroller"]').first();
  const box = await list.boundingBox();
  if (!box) throw new Error("file list is not visible");
  await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
  for (let i = 0; i < steps; i++) {
    await page.mouse.wheel(0, 600);
    await page.waitForTimeout(16);
  }
}

for (const count of [5_000, 50_000]) {
  test(`files perf: a ${count}-entry folder opens and scrolls`, async ({
    page,
    connectLive,
  }) => {
    test.setTimeout(300_000);
    await connectLive("sftp");
    const name = uniqueName(`perf${count}`);
    seed(`/home/tester/data/${name}`, count);
    await openFolder(page, "data");

    const requests = countApi(page);
    const started = Date.now();
    await main(page).getByRole("row", { name, exact: true }).click();
    await expect(
      main(page).locator('[role="row"][data-row]').first(),
    ).toBeVisible({
      timeout: 120_000,
    });
    const firstPaintMs = Date.now() - started;
    await expect(main(page).getByText(/items/).first()).toBeVisible();
    const openRequests = requests();

    const profile = process.env.PERF_PROFILE ? await startProfile(page) : null;
    const stop = await startPerf(page);
    await scrollList(page, 90);
    const scroll = await stop();
    if (profile) record(`profile-scroll-${count}`, { top: await profile() });
    record(`open-scroll-${count}`, {
      count,
      firstPaintMs,
      openRequests,
      ...scroll,
    });
  });
}

test("files perf: heap after 30 folder and preview round trips", async ({
  page,
  connectLive,
}) => {
  test.setTimeout(420_000);
  await connectLive("sftp");
  const name = uniqueName("cycle");
  const dir = `/home/tester/data/${name}`;
  seed(dir, 5_000);
  sh(`echo hello > ${dir}/aaa.txt && chown tester ${dir}/aaa.txt`);
  await openFolder(page, "data");

  const cycle = async () => {
    await openFolder(page, name);
    await main(page).getByRole("row", { name: "aaa.txt", exact: true }).click();
    await expect(main(page).getByText("hello").first()).toBeVisible();
    await main(page)
      .getByRole("navigation", { name: "Breadcrumb" })
      .getByRole("button", { name: "data" })
      .click();
    await expect(
      main(page).getByRole("row", { name, exact: true }),
    ).toBeVisible();
  };

  await cycle();
  const baseline = await heapUsedAfterGC(page);
  const requests = countApi(page);
  for (let i = 0; i < 30; i++) await cycle();
  const after = await heapUsedAfterGC(page);
  record("cycles-30", {
    heapBaseline: baseline,
    heapAfter: after,
    heapGrowthBytes: after - baseline,
    requestsPerCycle: Math.round((requests() / 30) * 10) / 10,
  });
  expect(after - baseline).toBeLessThan(30 << 20);
});
