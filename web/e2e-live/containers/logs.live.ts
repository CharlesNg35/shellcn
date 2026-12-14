import { readFileSync } from "node:fs";
import { seedLogTargets } from "./logTargets";
import { docker, targetContainer } from "../docker";
import { measureHeap, megabytes } from "../heap";
import { probeServer } from "../server";
import { expect, main, test } from "../smoke";
import { setTheme } from "../snap";
import {
  expectLinesFlowing,
  logCount,
  logViewport,
  measureFrames,
  openContainerTab,
  shot,
} from "../observability";

const follow = (page: Parameters<typeof main>[0]) =>
  main(page).locator('[data-test="log-follow"]:visible');

test.describe("container logs", () => {
  test.beforeAll(() => {
    // Seeding pulls an image on a fresh slot.
    test.setTimeout(180_000);
    seedLogTargets();
  });

  test("follows a 10k lines/s container smoothly and pauses on scroll-up", async ({
    page,
    connectLive,
  }) => {
    await connectLive("docker");
    await openContainerTab(page, "live-spam", "Logs");
    const viewport = logViewport(page);
    await expect(
      viewport.locator('[data-test="log-line"]').first(),
    ).toBeVisible({
      timeout: 20_000,
    });
    await page.waitForTimeout(3000);
    await shot(page, "logs-streaming-fast");

    const frames = await measureFrames(page, 5000);
    console.log("follow frames", JSON.stringify(frames));
    expect(frames.fps).toBeGreaterThan(30);

    await viewport.hover();
    await page.mouse.wheel(0, -800);
    await expect(follow(page)).toContainText("Paused");
    const jump = main(page).locator('[data-test="log-jump-latest"]');
    await expect(jump).toContainText(/new lines/);
    const firstVisible = await viewport
      .locator('[data-test="log-text"]')
      .first()
      .textContent();
    await page.waitForTimeout(1500);
    expect(
      await viewport.locator('[data-test="log-text"]').first().textContent(),
    ).toBe(firstVisible);
    await shot(page, "logs-paused-new-lines");

    await jump.click();
    await expect(follow(page)).toContainText("Following");
  });

  test("filters, highlights, toggles wrap and colors levels in both themes", async ({
    page,
    connectLive,
  }) => {
    await connectLive("docker");
    await openContainerTab(page, "live-spam", "Logs");
    const viewport = logViewport(page);
    await expect(
      viewport.locator('[data-test="log-line"]').first(),
    ).toBeVisible({
      timeout: 20_000,
    });
    await page.waitForTimeout(1500);
    await follow(page).click();

    await main(page).locator('[data-test="log-filter"]').fill("failed");
    await expect(logCount(page)).toContainText(/of/);
    await expect(viewport.locator("mark").first()).toHaveText("failed");
    await expect(
      viewport.locator('[data-level="error"]').first(),
    ).toBeVisible();
    await shot(page, "logs-filter-matches");

    await main(page).locator('[data-test="log-regex"]').click();
    await main(page).locator('[data-test="log-filter"]').fill("items/\\d+6$");
    await expect(viewport.locator("mark").first()).toHaveText(/items\/\d+6/);
    await main(page).locator('[data-test="log-filter"]').fill("([");
    await expect(logCount(page)).toContainText(/Invalid|Unterminated/i);
    await shot(page, "logs-filter-invalid-regex");
    await main(page).locator('[data-test="log-regex"]').click();

    await main(page)
      .locator('[data-test="log-filter"]')
      .fill("zz-no-such-line");
    await expect(main(page).getByText("No matching log lines.")).toBeVisible();
    await shot(page, "logs-filter-no-matches");

    await main(page).locator('[data-test="log-filter"]').fill("");
    await main(page).locator('[data-test="log-wrap"]').click();
    await shot(page, "logs-wrapped");
    await page.setViewportSize({ width: 760, height: 900 });
    await shot(page, "logs-narrow");
    await page.setViewportSize({ width: 1440, height: 900 });
    await setTheme(page, "dark");
    await follow(page).click();
    await page.waitForTimeout(800);
    await shot(page, "logs-dark");
    await setTheme(page, "light");
  });

  test("downloads the filtered lines under the container name", async ({
    page,
    connectLive,
  }) => {
    await connectLive("docker");
    await openContainerTab(page, "live-spam", "Logs");
    await expect(
      logViewport(page).locator('[data-test="log-line"]').first(),
    ).toBeVisible({
      timeout: 20_000,
    });
    await follow(page).click();
    await main(page).locator('[data-test="log-filter"]').fill("failed");
    await main(page).locator('[data-test="log-download"]').click();
    const [download] = await Promise.all([
      page.waitForEvent("download"),
      page.getByRole("menuitem", { name: "Filtered lines only" }).click(),
    ]);
    expect(download.suggestedFilename()).toMatch(
      /^live-spam-\d{8}-\d{6}\.log$/,
    );
    const text = readFileSync(await download.path(), "utf8");
    const lines = text.trimEnd().split("\n");
    expect(lines.length).toBeGreaterThan(10);
    for (const line of lines) {
      expect(line).toContain("failed");
      expect(line).not.toContain("\u001b");
    }
  });

  test("tty containers stream whole UTF-8 lines", async ({
    page,
    connectLive,
  }) => {
    await connectLive("docker");
    await openContainerTab(page, "live-tty", "Logs");
    const text = logViewport(page).locator('[data-test="log-text"]');
    await expect(text.first()).toContainText(/tty \d+ ✓ ünï/, {
      timeout: 20_000,
    });
    const lines = await text.allTextContents();
    for (const line of lines) expect(line).toMatch(/^tty \d+ ✓ ünï$/);
  });

  test("tail and since pickers re-stream from the server", async ({
    page,
    connectLive,
  }) => {
    await connectLive("docker");
    await openContainerTab(page, "live-flappy", "Logs");
    await expect(logCount(page)).toContainText(/lines/, { timeout: 20_000 });
    await main(page).locator('[data-test="log-tail"]').click();
    await page.getByRole("option", { name: "Last 100 lines" }).click();
    await expect(logCount(page)).toHaveText(/^\d+ lines$/);
    await page.waitForTimeout(1000);
    const count = Number(
      (await logCount(page).textContent())!.replace(/\D/g, ""),
    );
    expect(count).toBeLessThanOrEqual(100 + 2000);
    await main(page).locator('[data-test="log-since"]').click();
    await page.getByRole("option", { name: "Last 5 min" }).click();
    await expect(
      logViewport(page).locator('[data-test="log-line"]').first(),
    ).toBeVisible();
    await shot(page, "logs-range-pickers");
  });

  test("an exited container shows its log once and waits, bounded, for a restart", async ({
    page,
    connectLive,
  }) => {
    const engine = targetContainer("docker");
    try {
      docker("exec", engine, "docker", "rm", "-f", "live-done");
    } catch {
      // Not there from an earlier run.
    }
    docker(
      "exec",
      engine,
      "docker",
      "run",
      "-d",
      "--name",
      "live-done",
      "docker.io/library/alpine:3.20",
      "sh",
      "-c",
      "for i in $(seq 1 50); do echo done-line-$i; done",
    );
    const opened: string[] = [];
    page.on("websocket", (ws) => {
      if (ws.url().includes("logs")) opened.push(ws.url());
    });
    await connectLive("docker");
    await openContainerTab(page, "live-done", "Logs");
    await expect(logCount(page)).toHaveText("50 lines", { timeout: 20_000 });
    const before = opened.length;
    await expect(
      main(page).locator('[data-test="stream-status-label"]'),
    ).toHaveText("Log ended — waiting for the source to restart", {
      timeout: 20_000,
    });
    await page.waitForTimeout(20_000);
    await expect(logCount(page)).toHaveText("50 lines");
    await expect(
      logViewport(page).locator('[data-test="log-system"]'),
    ).toHaveCount(0);
    // One resume, then restart polls at 2, 5 and 10 s: no loop.
    expect(opened.length - before).toBeLessThanOrEqual(5);
    await shot(page, "logs-exited-container-waiting");
    docker("exec", engine, "docker", "rm", "-f", "live-done");
  });

  test("the Output picker shows stdout, stderr or both", async ({
    page,
    connectLive,
  }) => {
    const engine = targetContainer("docker");
    try {
      docker("exec", engine, "docker", "rm", "-f", "live-twostreams");
    } catch {
      // Not there from an earlier run.
    }
    docker(
      "exec",
      engine,
      "docker",
      "run",
      "-d",
      "--name",
      "live-twostreams",
      "docker.io/library/alpine:3.20",
      "sh",
      "-c",
      "for i in 1 2 3; do echo out-line-$i; echo err-line-$i >&2; done; sleep 3600",
    );
    try {
      await connectLive("docker");
      await openContainerTab(page, "live-twostreams", "Logs");
      const view = logViewport(page);
      await expect(logCount(page)).toHaveText("6 lines", { timeout: 20_000 });

      const output = main(page).getByRole("combobox", { name: "Output" });
      for (const [choice, shown, hidden] of [
        ["stderr only", "err-line-2", "out-line-2"],
        ["stdout only", "out-line-2", "err-line-2"],
      ] as const) {
        await output.click();
        await page.getByRole("option", { name: choice }).click();
        await expect(logCount(page)).toHaveText("3 lines", { timeout: 20_000 });
        await expect(view).toContainText(shown);
        await expect(view).not.toContainText(hidden);
      }
      await shot(page, "logs-output-stdout-only");

      await output.click();
      await page.getByRole("option", { name: "stdout and stderr" }).click();
      await expect(logCount(page)).toHaveText("6 lines", { timeout: 20_000 });
    } finally {
      docker("exec", engine, "docker", "rm", "-f", "live-twostreams");
    }
  });

  test("a crash-looping container stays followed across restarts", async ({
    page,
    connectLive,
  }) => {
    await connectLive("docker");
    await openContainerTab(page, "live-flappy", "Logs");
    await expect(logCount(page)).toContainText(/lines/, { timeout: 20_000 });
    // Viewer notices pass every filter, so this leaves only the resume marks.
    await main(page)
      .locator('[data-test="log-filter"]:visible')
      .fill("no line has this text");
    await expect(
      logViewport(page).locator('[data-test="log-system"]').first(),
    ).toBeVisible({ timeout: 120_000 });
    // Between runs it may be waiting for the restart, but it never gives up.
    const label = main(page).locator('[data-test="stream-status-label"]');
    for (let i = 0; i < 4; i += 1) {
      await page.waitForTimeout(5000);
      await expect(label).not.toHaveText("Log ended");
      await expect(label).not.toHaveText(/Stopped after/);
    }
    await shot(page, "logs-crash-loop-followed");
  });

  test("keyboard only: filter, follow, wrap and scroll", async ({
    page,
    connectLive,
  }) => {
    await connectLive("docker");
    await openContainerTab(page, "live-spam", "Logs");
    await expect(
      logViewport(page).locator('[data-test="log-line"]').first(),
    ).toBeVisible({
      timeout: 20_000,
    });
    await main(page).locator('[data-test="log-filter"]').focus();
    await page.keyboard.type("ERROR");
    await expect(logCount(page)).toContainText(/of/);
    await logViewport(page).focus();
    await page.keyboard.press("PageUp");
    await expect(follow(page)).toContainText("Paused");
    await page.keyboard.press("End");
    await expect(follow(page)).toContainText("Following");
    await shot(page, "logs-keyboard-focus");
  });

  test("survives a container restart mid-stream and podman logs work the same", async ({
    page,
    connectLive,
  }) => {
    await connectLive("podman");
    await openContainerTab(page, "live-spam", "Logs");
    await expect(
      logViewport(page).locator('[data-level="error"]').first(),
    ).toBeVisible({
      timeout: 20_000,
    });
    docker(
      "exec",
      targetContainer("podman"),
      "podman",
      "restart",
      "-t",
      "1",
      "live-spam",
    );
    await page.waitForTimeout(2000);
    await expectLinesFlowing(page);
    await shot(page, "logs-resumed-after-container-restart");
  });

  test("soak: high-rate follow keeps heap, FPS and server flat", async ({
    page,
    connectLive,
  }) => {
    const soakMs = Number(process.env.LIVE_SOAK_MS ?? 60_000);
    test.setTimeout(soakMs + 120_000);
    await connectLive("docker");
    await openContainerTab(page, "live-spam", "Logs");
    await expect(
      logViewport(page).locator('[data-test="log-line"]').first(),
    ).toBeVisible({
      timeout: 20_000,
    });
    await page.waitForTimeout(5000);
    const heap0 = (await measureHeap(page)).usedBytes;
    const server0 = await probeServer();
    const samples: string[] = [];
    const rounds = Math.max(1, Math.round(soakMs / 30_000));
    const fps: number[] = [];
    for (let i = 0; i < rounds; i += 1) {
      // Forced GC in the heap probe stalls the page; measure frames well after it.
      await page.waitForTimeout(Math.max(0, soakMs / rounds - 5000));
      const frames = await measureFrames(page, 5000);
      fps.push(frames.fps);
      const heap = megabytes((await measureHeap(page)).usedBytes);
      const server = await probeServer();
      const nodes = await page.evaluate(
        () => document.getElementsByTagName("*").length,
      );
      samples.push(
        `t=${Math.round(((i + 1) * soakMs) / rounds / 1000)}s fps=${frames.fps} long=${frames.longTasks}/${frames.longTaskMs}ms heap=${heap}MB nodes=${nodes} rss=${megabytes(server.rssBytes)}MB goroutines=${server.metrics.go_goroutines}`,
      );
    }
    const heap1 = (await measureHeap(page)).usedBytes;
    const server1 = await probeServer();
    console.log(
      `soak start heap=${megabytes(heap0)}MB rss=${megabytes(server0.rssBytes)}MB goroutines=${server0.metrics.go_goroutines}\n${samples.join("\n")}`,
    );
    // The shared live host is oversubscribed at times; the median shows the
    // viewer's own cost, the worst sample is logged above.
    const median = [...fps].sort((x, y) => x - y)[Math.floor(fps.length / 2)];
    expect(median).toBeGreaterThan(30);
    expect(heap1).toBeLessThan(heap0 * 1.5 + 16 * 1024 * 1024);
    expect(server1.rssBytes).toBeLessThan(
      server0.rssBytes * 1.5 + 32 * 1024 * 1024,
    );
    expect(server1.metrics.go_goroutines).toBeLessThan(
      server0.metrics.go_goroutines + 20,
    );
  });
});
