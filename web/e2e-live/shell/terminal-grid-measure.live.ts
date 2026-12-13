import { appendFileSync, mkdirSync } from "node:fs";
import { resolve } from "node:path";
import type { Page } from "@playwright/test";
import { live } from "../env";
import { connectionSpecs } from "../connections";
import { manifestField, pluginManifest } from "../manifest";
import {
  createConnection,
  expect,
  openConnection,
  test,
  uniqueName,
} from "../fixtures";
import {
  checkPaneSizes,
  domNodes,
  heapMb,
  inputLatency,
  installGridProbe,
  median,
  openSockets,
  percentile,
  resizeFrames,
  serverGauges,
  startFrames,
} from "../terminal-grid-probe";
import {
  allConnected,
  broadcastLine,
  buildGrid,
  focusPane,
  panes,
  reset,
  split,
  statuses,
} from "../terminal-grid-helpers";

// A measurement run, not a regression check: it records numbers for the grid at
// 1/4/9/16 panes. Run with LIVE_TG_MEASURE=<label>.
const label = process.env.LIVE_TG_MEASURE ?? "";
test.skip(!label, "set LIVE_TG_MEASURE to run the grid measurements");

const outDir = resolve(live.root, "tmp/screens/terminal-grid");
const outFile = resolve(live.root, `tmp/terminal-grid-${label}.jsonl`);
const name = uniqueName("live-ssh-gridm");

function record(entry: Record<string, unknown>): void {
  const line = JSON.stringify({ label, ...entry });
  console.log(line);
  appendFileSync(outFile, `${line}\n`);
}

test.beforeAll(async ({ browser }) => {
  mkdirSync(outDir, { recursive: true });
  const page = await browser.newPage();
  const manifest = await pluginManifest(page.request, "ssh");
  const fields: Record<string, unknown> = {
    ...connectionSpecs.ssh.fields(manifest),
  };
  try {
    manifestField(manifest, "terminal_layout");
    fields.terminal_layout = { select: "Terminal grid" };
  } catch {
    /* every terminal is a grid */
  }
  await createConnection(page, manifest.title, name, fields as never);
  await page.close();
});

// "cdp" moves Playwright's mouse every 16 ms, so each step waits on a CDP
// round trip and pauses under load; "frame" dispatches one move per animation
// frame inside the page, as a real pointer does.
type DragMode = "cdp" | "frame";

async function dragGutter(
  page: Page,
  ms: number,
  mode: DragMode = "cdp",
): Promise<number> {
  const gutter = page.locator('[data-pc-section="gutter"]').first();
  const box = await gutter.boundingBox();
  if (!box) return 0;
  const x = box.x + box.width / 2;
  const y = box.y + box.height / 2;
  const before = await resizeFrames(page);
  const horizontal = box.height > box.width;
  await page.mouse.move(x, y);
  await page.mouse.down();
  if (mode === "frame") {
    await page.evaluate(
      ({ x, y, ms, horizontal }) =>
        new Promise<void>((done) => {
          const start = performance.now();
          const step = (now: number) => {
            const t = (now - start) / ms;
            const offset = Math.sin(Math.min(1, t) * Math.PI * 4) * 120;
            document.dispatchEvent(
              new MouseEvent("mousemove", {
                bubbles: true,
                clientX: horizontal ? x + offset : x,
                clientY: horizontal ? y : y + offset,
              }),
            );
            if (t < 1) requestAnimationFrame(step);
            else done();
          };
          requestAnimationFrame(step);
        }),
      { x, y, ms, horizontal },
    );
  } else {
    const steps = Math.round(ms / 16);
    for (let i = 0; i < steps; i += 1) {
      const offset = Math.sin((i / steps) * Math.PI * 4) * 120;
      await page.mouse.move(
        horizontal ? x + offset : x,
        horizontal ? y : y + offset,
        { steps: 1 },
      );
      await page.waitForTimeout(16);
    }
  }
  // Released away from where it started, so every pane it touches must end
  // up with a new size.
  await page.mouse.move(horizontal ? x + 60 : x, horizontal ? y : y + 60);
  await page.mouse.up();
  await page.waitForTimeout(600);
  return (await resizeFrames(page)) - before;
}

test("grid measurements at 1, 4, 9 and 16 panes", async ({ page }) => {
  test.setTimeout(1_500_000);
  await installGridProbe(page);
  await openConnection(page, name);
  await allConnected(page, 1);

  const sides = (process.env.LIVE_TG_SIDES ?? "1,2,3,4").split(",").map(Number);
  for (const side of sides) {
    const n = side * side;
    let buildMs: number;
    try {
      buildMs = await buildGrid(page, side);
    } catch (e) {
      await page.screenshot({
        path: resolve(outDir, `${label}-grid-${n}-failed.png`),
      });
      record({ panes: n, failed: String(e).split("\n")[0] });
      await page.goto("/");
      await openConnection(page, name);
      await expect(statuses(page).first()).toHaveText("Connected", {
        timeout: 30_000,
      });
      await reset(page);
      await buildGrid(page, 3);
      break;
    }
    await page.waitForTimeout(500);
    await page.screenshot({ path: resolve(outDir, `${label}-grid-${n}.png`) });

    const idle = await startFrames(page);
    await page.waitForTimeout(2000);
    const idleFrames = await idle();

    await focusPane(page, 0);
    await page.keyboard.type("export TG_QUIET=1");
    await page.keyboard.press("Enter");
    const latencyIdle = await inputLatency(page, 10);

    // Every other pane floods for 8 s while pane 0 measures typing latency;
    // a single pane floods itself.
    const flood = await startFrames(page);
    const started = Date.now();
    await broadcastLine(
      page,
      `[ -n "$TG_QUIET" ${n === 1 ? "-a 1 = 0 " : ""}] || timeout 8 yes 'flood-0123456789abcdefghijklmnopqrstuvwxyz-0123456789'`,
    );
    await page.waitForTimeout(1000);
    const latencyFlood = n > 1 ? await inputLatency(page, 8) : [];
    await page.waitForTimeout(Math.max(0, 6000 - (Date.now() - started)));
    await page.screenshot({
      path: resolve(outDir, `${label}-grid-${n}-flood.png`),
    });
    const floodFrames = await flood();
    await page.waitForTimeout(Math.max(0, 11000 - (Date.now() - started)));

    const drag: Record<string, unknown> = {};
    if (n > 1) {
      for (const mode of ["frame", "cdp"] as const) {
        const sampler = await startFrames(page);
        const frames = await dragGutter(page, 3000, mode);
        drag[mode] = { ...(await sampler()), ptyResizes: frames };
        await page.waitForTimeout(500);
      }
    }

    const sizes = await checkPaneSizes(page, panes(page), `n${n}`);
    const mismatched = sizes.filter((s) => s.pty !== s.sent || !s.fits);

    record({
      panes: n,
      buildMs,
      idle: idleFrames,
      latencyIdle: {
        median: median(latencyIdle),
        p95: percentile(latencyIdle, 0.95),
      },
      flood: floodFrames,
      latencyFlood: {
        median: median(latencyFlood),
        p95: percentile(latencyFlood, 0.95),
        max: Math.max(0, ...latencyFlood),
      },
      drag,
      sizeMismatches: mismatched,
      sockets: await openSockets(page),
      server: await serverGauges(),
    });
  }

  // Window resize with the largest grid.
  const viewports = [
    { width: 1100, height: 700 },
    { width: 1600, height: 1000 },
    { width: 1280, height: 800 },
    { width: 1440, height: 900 },
  ];
  const resizeSampler = await startFrames(page);
  const resizeBefore = await resizeFrames(page);
  for (let i = 0; i < 3; i += 1) {
    for (const vp of viewports) {
      await page.setViewportSize(vp);
      await page.waitForTimeout(120);
    }
  }
  await page.waitForTimeout(800);
  const windowResize = {
    ...(await resizeSampler()),
    resizeFrames: (await resizeFrames(page)) - resizeBefore,
  };
  const afterResize = await checkPaneSizes(page, panes(page), "vp");
  record({
    scenario: "window-resize",
    panes: await panes(page).count(),
    windowResize,
    sizeMismatches: afterResize.filter((s) => s.pty !== s.sent || !s.fits),
  });

  // TUIs while resizing: vim, htop and tmux in the first three panes.
  await reset(page);
  await split(page, 0, "D");
  await split(page, 1, "E");
  await allConnected(page, 3);
  const apps = ["vim /etc/os-release", "htop", "tmux"];
  for (let i = 0; i < 3; i += 1) {
    await focusPane(page, i);
    await page.keyboard.type(apps[i]);
    await page.keyboard.press("Enter");
  }
  await page.waitForTimeout(1500);
  await dragGutter(page, 2000);
  await page.setViewportSize({ width: 1200, height: 760 });
  await page.waitForTimeout(800);
  await page.screenshot({ path: resolve(outDir, `${label}-tuis-resized.png`) });
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.waitForTimeout(800);
  await page.screenshot({ path: resolve(outDir, `${label}-tuis.png`) });
  await focusPane(page, 0);
  await page.keyboard.press("Escape");
  await page.keyboard.type(":q!");
  await page.keyboard.press("Enter");
  await focusPane(page, 1);
  await page.keyboard.press("q");
  await focusPane(page, 2);
  await page.keyboard.type("exit");
  await page.keyboard.press("Enter");
  await page.waitForTimeout(500);

  // Split/close cycles: heap, DOM and sockets must return to baseline.
  await reset(page);
  await allConnected(page, 1);
  for (let i = 0; i < 3; i += 1) {
    await split(page, 0, "D");
    await allConnected(page, 2);
    await focusPane(page, 1);
    await page.keyboard.press("Control+Shift+X");
    await allConnected(page, 1);
  }
  await page.waitForTimeout(1000);
  const base = {
    heapMb: await heapMb(page),
    dom: await domNodes(page),
    sockets: await openSockets(page),
    server: await serverGauges(),
  };
  const heapSeries: number[] = [];
  const cycleStarted = Date.now();
  for (let i = 0; i < 50; i += 1) {
    await split(page, 0, "D");
    await allConnected(page, 2);
    await focusPane(page, 1);
    await page.keyboard.press("Control+Shift+X");
    await allConnected(page, 1);
    if (i % 10 === 9) heapSeries.push(await heapMb(page));
  }
  await page.waitForTimeout(1500);
  const after = {
    heapMb: await heapMb(page),
    dom: await domNodes(page),
    sockets: await openSockets(page),
    server: await serverGauges(),
  };
  record({
    scenario: "split-close-50",
    msPerCycle: Math.round((Date.now() - cycleStarted) / 50),
    base,
    after,
    heapSeries,
  });

  // Switching workspace tabs away and back.
  await split(page, 0, "D");
  await allConnected(page, 2);
  const socketsBefore = await openSockets(page);
  const files = page.getByRole("tab", { name: "Files" });
  const terminalTab = page.getByRole("tab", { name: "Terminal" });
  const switchStarted = Date.now();
  for (let i = 0; i < 10; i += 1) {
    await files.click();
    await terminalTab.click();
    await expect(panes(page)).toHaveCount(2);
  }
  await allConnected(page, 2);
  record({
    scenario: "tab-switch-10",
    msPerSwitch: Math.round((Date.now() - switchStarted) / 10),
    socketsBefore,
    socketsAfter: await openSockets(page),
  });
});
