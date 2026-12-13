import { execFileSync } from "node:child_process";
import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { resolve } from "node:path";
import type { CDPSession, Page } from "@playwright/test";
import { createLiveConnection, type LiveProtocol } from "../connections";
import { selectConnection } from "../fixtures";
import { measureHeap, megabytes } from "../heap";
import { live } from "../env";
import { goOffline } from "../network";
import { probeServer, type ServerProbe } from "../server";
import { expect, expectPaintedCanvas, main, test } from "../smoke";
import { docker, targetContainer } from "../docker";
import {
  canvas,
  clickRemote,
  onTarget,
  restartTarget,
  targetUp,
  viewport,
} from "./desktop";
import { perfSpec } from "../perf";

perfSpec();

// Before/after measurements of the remote desktop experience; opt in with
// LIVE_MEASURE=1. LIVE_MEASURE_PHASE names the output files, and
// LIVE_MEASURE_SOAK_SECONDS shortens the long session.
test.skip(
  !process.env.LIVE_MEASURE,
  "set LIVE_MEASURE=1 to run desktop measurements",
);

const phase = process.env.LIVE_MEASURE_PHASE ?? "run";
const soakSeconds = Number(process.env.LIVE_MEASURE_SOAK_SECONDS ?? 600);
const cycles = Number(process.env.LIVE_MEASURE_CYCLES ?? 30);
const outDir = resolve(live.root, "tmp/screens/remote-desktop-pro");
mkdirSync(outDir, { recursive: true });

const targets: Array<{
  label: string;
  protocol: LiveProtocol;
  service: string;
  port: number;
}> = [
  { label: "vnc", protocol: "vnc", service: "vnc", port: 5900 },
  { label: "rdp", protocol: "rdp", service: "rdp", port: 3389 },
];

function loadAverage(): string {
  return readFileSync("/proc/loadavg", "utf8").split(" ").slice(0, 3).join(" ");
}

function median(values: number[]): number {
  const ok = values.filter((v) => v >= 0).sort((a, b) => a - b);
  return ok.length ? ok[Math.floor(ok.length / 2)] : -1;
}

function serverCpuSeconds(pid: number): number {
  const stat = execFileSync("cat", [`/proc/${pid}/stat`], { encoding: "utf8" });
  const fields = stat.slice(stat.lastIndexOf(")") + 2).split(" ");
  return (Number(fields[11]) + Number(fields[12])) / 100;
}

function summary(p: ServerProbe) {
  return {
    rssMB: megabytes(p.rssBytes),
    goroutines: p.metrics.go_goroutines,
    wsConnections: p.metrics.shellcn_ws_connections,
    channelsOpen: p.metrics.shellcn_channels_open,
    fds: p.openFds,
    threads: p.threads,
  };
}

async function shot(page: Page, name: string): Promise<void> {
  await page.screenshot({ path: resolve(outDir, `${phase}-${name}.png`) });
}

async function wsBytes(cdp: CDPSession): Promise<() => number> {
  await cdp.send("Network.enable");
  let bytes = 0;
  cdp.on("Network.webSocketFrameReceived", ({ response }) => {
    bytes +=
      response.opcode === 2
        ? Math.floor((response.payloadData.length * 3) / 4)
        : response.payloadData.length;
  });
  return () => bytes;
}

async function tabCpuSeconds(cdp: CDPSession): Promise<number> {
  const { metrics } = await cdp.send("Performance.getMetrics");
  return metrics.find((m) => m.name === "TaskDuration")?.value ?? 0;
}

// Resolves with the ms from now until the desktop canvas shows a picture.
function firstFrame(page: Page): Promise<number> {
  return page.evaluate(
    () =>
      new Promise<number>((done) => {
        const t0 = performance.now();
        const tick = () => {
          const el = document.querySelector(
            '[aria-label="Remote desktop viewport"] canvas',
          ) as HTMLCanvasElement | null;
          const ctx = el?.getContext("2d");
          if (el && ctx && el.width > 0 && el.height > 0) {
            const { data } = ctx.getImageData(0, 0, el.width, el.height);
            const colours = new Set<number>();
            for (let i = 0; i < data.length && colours.size < 3; i += 4 * 97)
              colours.add((data[i] << 16) | (data[i + 1] << 8) | data[i + 2]);
            if (colours.size >= 3) return done(performance.now() - t0);
          }
          if (performance.now() - t0 > 60_000) return done(-1);
          requestAnimationFrame(tick);
        };
        requestAnimationFrame(tick);
      }),
  );
}

// Arms a watcher on a remote-pixel region and resolves with the ms until it
// changes; the caller triggers the input right after arming.
async function armChange(
  page: Page,
  region: { x: number; y: number; w: number; h: number },
): Promise<{ changed: Promise<number> }> {
  const handle = canvas(page).evaluate(
    (el: HTMLCanvasElement, r) =>
      new Promise<number>((done) => {
        const ctx = el.getContext("2d")!;
        const read = () => {
          const { data } = ctx.getImageData(r.x, r.y, r.w, r.h);
          let h = 0;
          for (let j = 0; j < data.length; j += 4 * 3)
            h = (h * 31 + data[j] + data[j + 1] * 7) | 0;
          return h;
        };
        const start = read();
        (window as unknown as { __armed: number }).__armed = 1;
        const t0 = performance.now();
        const tick = () => {
          if (read() !== start) done(performance.now() - t0);
          else if (performance.now() - t0 > 3000) done(-1);
          else requestAnimationFrame(tick);
        };
        requestAnimationFrame(tick);
      }),
    region,
  );
  await page.waitForFunction(
    () => (window as unknown as { __armed?: number }).__armed === 1,
  );
  await page.evaluate(() => {
    delete (window as unknown as { __armed?: number }).__armed;
  });
  return { changed: handle };
}

async function keyLatency(page: Page, samples: number): Promise<number[]> {
  const out: number[] = [];
  for (let i = 0; i < samples; i++) {
    const { changed } = await armChange(page, {
      x: 40,
      y: 40,
      w: 720,
      h: 460,
    });
    await page.keyboard.press(i % 2 ? "Backspace" : "x");
    out.push(Math.round(await changed));
    await page.waitForTimeout(250);
  }
  return out;
}

// twm shows its root menu while a button is held on the background.
async function mouseLatency(page: Page, samples: number): Promise<number[]> {
  const out: number[] = [];
  const box = await canvas(page).boundingBox();
  if (!box) throw new Error("no canvas box");
  const at = (x: number, y: number) => ({
    x: box.x + (box.width * x) / 1280,
    y: box.y + (box.height * y) / 800,
  });
  for (let i = 0; i < samples; i++) {
    const p = at(1000, 600);
    await page.mouse.move(p.x, p.y);
    await page.waitForTimeout(150);
    const { changed } = await armChange(page, {
      x: 950,
      y: 550,
      w: 300,
      h: 240,
    });
    await page.mouse.down();
    out.push(Math.round(await changed));
    await page.waitForTimeout(150);
    await page.mouse.up();
    await page.waitForTimeout(300);
  }
  return out;
}

// Counts distinct canvas pictures per second while fn runs.
async function updatesWhile(
  page: Page,
  fn: () => Promise<void>,
): Promise<{ updatesPerSecond: number; fps: number }> {
  await canvas(page).evaluate((el: HTMLCanvasElement) => {
    const ctx = el.getContext("2d")!;
    const s = { changes: 0, frames: 0, start: performance.now(), on: true };
    let last = 0;
    const tick = () => {
      if (!s.on) return;
      s.frames++;
      const { data } = ctx.getImageData(0, 0, el.width, el.height);
      let h = 0;
      for (let i = 0; i < data.length; i += 4 * 61) h = (h * 31 + data[i]) | 0;
      if (h !== last) s.changes++;
      last = h;
      requestAnimationFrame(tick);
    };
    requestAnimationFrame(tick);
    (window as unknown as { __upd: typeof s }).__upd = s;
  });
  await fn();
  return page.evaluate(() => {
    const s = (
      window as unknown as {
        __upd: { changes: number; frames: number; start: number; on: boolean };
      }
    ).__upd;
    s.on = false;
    const secs = (performance.now() - s.start) / 1000;
    return {
      updatesPerSecond: Math.round((s.changes / secs) * 10) / 10,
      fps: Math.round((s.frames / secs) * 10) / 10,
    };
  });
}

async function dragWindow(page: Page): Promise<void> {
  const box = await canvas(page).boundingBox();
  if (!box) throw new Error("no canvas box");
  const at = (x: number, y: number) => ({
    x: box.x + (box.width * x) / 1280,
    y: box.y + (box.height * y) / 800,
  });
  for (let round = 0; round < 3; round++) {
    const from = at(300, 48);
    await page.mouse.move(from.x, from.y);
    await page.mouse.down();
    for (let i = 1; i <= 40; i++) {
      const p = at(300 + i * 6, 48 + i * 3);
      await page.mouse.move(p.x, p.y);
      await page.waitForTimeout(25);
    }
    for (let i = 39; i >= 0; i--) {
      const p = at(300 + i * 6, 48 + i * 3);
      await page.mouse.move(p.x, p.y);
      await page.waitForTimeout(25);
    }
    await page.mouse.up();
  }
}

async function connected(page: Page): Promise<void> {
  await expectPaintedCanvas(page);
}

async function disconnect(page: Page): Promise<void> {
  await main(page).getByRole("button", { name: "Disconnect" }).click();
  await expect(
    main(page).getByRole("button", { name: "Connect", exact: true }),
  ).toBeVisible();
}

function readout(page: Page) {
  return main(page).getByTestId("desktop-readout");
}

// Breaks the session, heals it, then times until the desktop is live again.
// Old builds need the user to press Reconnect; new ones recover on their own.
async function reconnectTime(
  page: Page,
  breakIt: () => Promise<void>,
  heal: () => Promise<void>,
): Promise<{ ms: number; manual: boolean; dropped: boolean }> {
  await breakIt();
  await page.waitForTimeout(3000);
  const dropped = !(await readout(page)
    .isVisible()
    .catch(() => false));
  await heal();
  const t0 = Date.now();
  let manual = false;
  while (Date.now() - t0 < 60_000) {
    if (
      await readout(page)
        .isVisible()
        .catch(() => false)
    )
      break;
    const button = main(page).getByRole("button", { name: /^Reconnect/ });
    if (
      Date.now() - t0 > 10_000 &&
      (await button
        .first()
        .isVisible()
        .catch(() => false))
    ) {
      manual = true;
      await button
        .first()
        .click()
        .catch(() => undefined);
    }
    await page.waitForTimeout(250);
  }
  await connected(page);
  return { ms: Date.now() - t0, manual, dropped };
}

for (const target of targets) {
  test(`${target.label}: measure first frame, latency, frame rate, soak, cycles and reconnect`, async ({
    page,
    issues,
  }) => {
    test.setTimeout((soakSeconds + 900) * 1000);
    issues.allow(/ERR_INTERNET_DISCONNECTED/);
    const loadStart = loadAverage();
    await restartTarget(target.service, target.port);
    const conn = await createLiveConnection(page, target.protocol);
    const cdp = await page.context().newCDPSession(page);
    await cdp.send("Performance.enable");
    const bytes = await wsBytes(cdp);

    // Time to first frame, cold then warm.
    const firstFrames: number[] = [];
    await selectConnection(page, conn.name);
    let frame = firstFrame(page);
    await main(page)
      .getByRole("button", { name: "Connect", exact: true })
      .click();
    firstFrames.push(Math.round(await frame));
    await shot(page, `${target.label}-connected`);
    for (let i = 0; i < 4; i++) {
      await disconnect(page);
      frame = firstFrame(page);
      await main(page)
        .getByRole("button", { name: "Connect", exact: true })
        .click();
      firstFrames.push(Math.round(await frame));
    }
    await connected(page);

    await clickRemote(page, 300, 200);
    await viewport(page).focus();
    await clickRemote(page, 300, 200);
    const latencyLoad = loadAverage();
    const keys = await keyLatency(page, 12);
    const mouse = await mouseLatency(page, 8);

    const dragCpu0 = await tabCpuSeconds(cdp);
    const dragT0 = Date.now();
    const drag = await updatesWhile(page, () => dragWindow(page));
    const dragTabCpu =
      ((await tabCpuSeconds(cdp)) - dragCpu0) / ((Date.now() - dragT0) / 1000);
    await shot(page, `${target.label}-after-drag`);

    // Long session with constant screen activity.
    onTarget(
      target.service,
      // xrdp runs each logon on its own display as the logged-on user, so
      // flood every display, as that user when there is one.
      `for x in /tmp/.X11-unix/X*; do d=:\${x#/tmp/.X11-unix/X}; c="DISPLAY=$d nohup xterm -geometry 110x45+0+0 -e sh -c 'while :; do ls -lR /usr; done' >/dev/null 2>&1 &"; if id tester >/dev/null 2>&1; then su tester -s /bin/sh -c "XAUTHORITY=/home/tester/.Xauthority $c"; else sh -c "$c"; fi; done`,
    );
    await page.waitForTimeout(3000);
    const animation = await updatesWhile(page, () => page.waitForTimeout(8000));
    await shot(page, `${target.label}-animation`);
    const pid = (await probeServer()).pid;
    const soakStart = await probeServer();
    const cpu0 = serverCpuSeconds(pid);
    const tab0 = await tabCpuSeconds(cdp);
    const bytes0 = bytes();
    const t0 = Date.now();
    const series: Array<Record<string, number>> = [];
    for (let t = 60; t <= soakSeconds; t += 60) {
      await page.waitForTimeout(60_000);
      const p = await probeServer();
      const heap = await measureHeap(page);
      series.push({
        t,
        heapMB: megabytes(heap.usedBytes),
        rssMB: megabytes(p.rssBytes),
        goroutines: p.metrics.go_goroutines,
      });
    }
    const secs = (Date.now() - t0) / 1000;
    const soak = {
      seconds: Math.round(secs),
      serverCpuPercent:
        Math.round(((serverCpuSeconds(pid) - cpu0) / secs) * 1000) / 10,
      tabCpuPercent:
        Math.round((((await tabCpuSeconds(cdp)) - tab0) / secs) * 1000) / 10,
      bandwidthKBps: Math.round((bytes() - bytes0) / 1024 / secs),
      start: summary(soakStart),
      end: summary(await probeServer()),
      series,
    };
    onTarget(
      target.service,
      "pkill -f 'xterm -geometr[y] 110x45'; pkill -f 'ls -l[R] /usr'; true",
    );
    await shot(page, `${target.label}-soak-end`);

    // Open/close cycles: sockets, goroutines and heap back to baseline.
    await disconnect(page);
    await page.waitForTimeout(3000);
    const base = summary(await probeServer());
    const heapBase = megabytes((await measureHeap(page)).usedBytes);
    for (let i = 0; i < cycles; i++) {
      await main(page)
        .getByRole("button", { name: "Connect", exact: true })
        .click();
      await connected(page);
      await disconnect(page);
    }
    await page.waitForTimeout(3000);
    const after = summary(await probeServer());
    const heapAfter = megabytes((await measureHeap(page)).usedBytes);

    // Reconnect after a network drop and after a server restart.
    await main(page)
      .getByRole("button", { name: "Connect", exact: true })
      .click();
    await connected(page);
    let restore: (() => Promise<void>) | null = null;
    const offline = await reconnectTime(
      page,
      async () => {
        restore = await goOffline(page);
        await shot(page, `${target.label}-offline`);
      },
      async () => {
        await restore?.();
      },
    );
    const targetRestart = await reconnectTime(
      page,
      async () => {
        docker("restart", "-t", "1", targetContainer(target.service));
        await shot(page, `${target.label}-target-restarted`);
      },
      async () => {
        await expect
          .poll(() => targetUp(target.service, target.port), {
            timeout: 30_000,
          })
          .toBe("up");
      },
    );
    const restart = await reconnectTime(
      page,
      async () => {
        execFileSync(
          resolve(live.root, "test/live/slot.sh"),
          [String(process.env.LIVE_SLOT), "restart-server"],
          { stdio: "ignore" },
        );
        await shot(page, `${target.label}-server-restarted`);
      },
      async () => undefined,
    );
    await shot(page, `${target.label}-reconnected`);

    const result = {
      phase,
      target: target.label,
      loadAverage: { start: loadStart, end: loadAverage() },
      firstFrameMs: {
        cold: firstFrames[0],
        warmMedian: median(firstFrames.slice(1)),
        all: firstFrames,
      },
      latencyLoadAverage: latencyLoad,
      keyLatencyMs: { median: median(keys), all: keys },
      mouseLatencyMs: { median: median(mouse), all: mouse },
      drag: { ...drag, tabCpuPercent: Math.round(dragTabCpu * 1000) / 10 },
      animation,
      soak,
      cycles: {
        count: cycles,
        base,
        after,
        heapBaseMB: heapBase,
        heapAfterMB: heapAfter,
      },
      reconnect: { offline, targetRestart, serverRestart: restart },
    };
    writeFileSync(
      resolve(outDir, `${phase}-${target.label}.json`),
      JSON.stringify(result, null, 2),
    );
    console.log(
      "MEASURE",
      JSON.stringify({ ...result, soak: { ...soak, series: undefined } }),
    );
  });
}
