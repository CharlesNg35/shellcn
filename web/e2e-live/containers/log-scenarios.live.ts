import { execFileSync } from "node:child_process";
import { seedLogTargets } from "./logTargets";
import { copyFileSync, mkdirSync } from "node:fs";
import { resolve } from "node:path";
import { live } from "../env";
import { measureHeap, megabytes } from "../heap";
import { expect, main, test } from "../smoke";
import {
  expectLinesFlowing,
  logViewport,
  measureFrames,
  openContainerTab,
  screensDir,
  shot,
} from "../observability";

const firstLine = (page: Parameters<typeof main>[0]) =>
  logViewport(page).locator('[data-test="log-line"]').first();

// Recordings are for reviewing a run by eye; CI keeps only failures' videos.
if (process.env.LIVE_VIDEO === "on") {
  test.use({ video: { mode: "on", size: { width: 1280, height: 720 } } });
}

test.describe("log scenarios", () => {
  test.beforeAll(() => {
    // Seeding pulls an image on a fresh slot.
    test.setTimeout(180_000);
    seedLogTargets();
  });

  test("records high-rate follow, scroll-up and jump", async ({
    page,
    connectLive,
  }, info) => {
    await connectLive("docker");
    await openContainerTab(page, "live-spam", "Logs");
    await expect(firstLine(page)).toBeVisible({ timeout: 20_000 });
    await page.waitForTimeout(3000);
    await logViewport(page).hover();
    for (let i = 0; i < 6; i += 1) {
      await page.mouse.wheel(0, -400);
      await page.waitForTimeout(400);
    }
    await page.waitForTimeout(2000);
    await main(page).locator('[data-test="log-jump-latest"]').click();
    await page.waitForTimeout(3000);
    const video = page.video();
    await page.close();
    if (video) {
      mkdirSync(screensDir, { recursive: true });
      copyFileSync(await video.path(), resolve(screensDir, "logs-follow.webm"));
      info.annotations.push({ type: "video", description: "logs-follow.webm" });
    }
  });

  test("resumes by itself after a server restart and on a slow network", async ({
    page,
    connectLive,
    issues,
  }) => {
    test.setTimeout(180_000);
    // Until the agent re-enrolls with the restarted server, resume attempts fail.
    issues.allow(/WebSocket connection to .* failed/);
    issues.allow(/status of 50[23]/);
    await connectLive("docker");
    await openContainerTab(page, "live-spam", "Logs");
    await expect(firstLine(page)).toBeVisible({ timeout: 20_000 });

    execFileSync(resolve(live.root, "test/live/slot.sh"), [
      String(live.slot),
      "restart-server",
    ]);
    await page.waitForTimeout(2000);
    await expectLinesFlowing(page, 90_000);
    await shot(page, "logs-resumed-after-server-restart");

    const cdp = await page.context().newCDPSession(page);
    await cdp.send("Network.emulateNetworkConditions", {
      offline: false,
      latency: 400,
      downloadThroughput: (512 * 1024) / 8,
      uploadThroughput: (256 * 1024) / 8,
    });
    await page.waitForTimeout(8000);
    const frames = await measureFrames(page, 4000);
    console.log("slow network frames", JSON.stringify(frames));
    expect(frames.fps).toBeGreaterThan(30);
    await shot(page, "logs-slow-network");
    await cdp.send("Network.emulateNetworkConditions", {
      offline: false,
      latency: 0,
      downloadThroughput: -1,
      uploadThroughput: -1,
    });
  });

  test("ten log tabs and tab switching stay responsive", async ({
    page,
    connectLive,
  }) => {
    test.setTimeout(240_000);
    await connectLive("docker");
    const containers = [
      "live-spam",
      "live-tty",
      "live-flappy",
      "live-idle",
      "live-logger",
      "live-svc.1",
      "live-svc.2",
      "live-extra-1",
      "live-extra-2",
      "live-extra-3",
    ];
    for (const name of containers) {
      await openContainerTab(page, name, "Logs");
      await expect(
        main(page).locator('[data-test="log-count"]:visible'),
      ).toBeVisible({ timeout: 20_000 });
    }
    await page.waitForTimeout(5000);
    const heap = megabytes((await measureHeap(page)).usedBytes);
    const frames = await measureFrames(page, 5000);
    console.log("ten tabs", JSON.stringify({ heap, ...frames }));
    expect(frames.fps).toBeGreaterThan(30);

    await page.evaluate(() => {
      Object.defineProperty(document, "visibilityState", {
        configurable: true,
        get: () => "hidden",
      });
      document.dispatchEvent(new Event("visibilitychange"));
    });
    await page.waitForTimeout(5000);
    await page.evaluate(() => {
      Object.defineProperty(document, "visibilityState", {
        configurable: true,
        get: () => "visible",
      });
      document.dispatchEvent(new Event("visibilitychange"));
    });
    await expect(firstLine(page)).toBeVisible({ timeout: 20_000 });
    await shot(page, "logs-ten-tabs");
  });
});
