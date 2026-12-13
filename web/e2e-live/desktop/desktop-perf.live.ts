import { readFileSync, writeFileSync } from "node:fs";
import { resolve } from "node:path";
import type { Page } from "@playwright/test";
import { createLiveConnection, type LiveProtocol } from "../connections";
import { openConnection } from "../fixtures";
import { measureHeap, megabytes } from "../heap";
import { live } from "../env";
import { expect, expectPaintedCanvas, main, test } from "../smoke";
import { canvas, clickRemote, onTarget, screenPath, viewport } from "./desktop";
import { perfSpec } from "../perf";

perfSpec();

// Long measurements; run with LIVE_SOAK=1.
test.skip(
  !process.env.LIVE_SOAK,
  "set LIVE_SOAK=1 to run desktop soak measurements",
);

const soakSeconds = Number(process.env.LIVE_SOAK_SECONDS ?? 300);

function serverPid(): number {
  return Number(
    readFileSync(resolve(live.stateDir, "server.pid"), "utf8").trim(),
  );
}

function sampleServer(pid: number): {
  cpuSeconds: number;
  rssMB: number;
  threads: number;
} {
  const stat = readFileSync(`/proc/${pid}/stat`, "utf8");
  const fields = stat.slice(stat.lastIndexOf(")") + 2).split(" ");
  const ticks = Number(fields[11]) + Number(fields[12]);
  const status = readFileSync(`/proc/${pid}/status`, "utf8");
  const rss = Number(/VmRSS:\s+(\d+)/.exec(status)?.[1] ?? 0);
  const threads = Number(/Threads:\s+(\d+)/.exec(status)?.[1] ?? 0);
  return {
    cpuSeconds: ticks / 100,
    rssMB: Math.round(rss / 102.4) / 10,
    threads,
  };
}

async function countWebSocketBytes(page: Page): Promise<() => number> {
  const cdp = await page.context().newCDPSession(page);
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

// Visual updates per second and input-to-paint latency, sampled in the page.
async function measureResponsiveness(
  page: Page,
): Promise<{ updatesPerSecond: number; inputLatencyMs: number[] }> {
  const updatesPerSecond = await canvas(page).evaluate(
    (el: HTMLCanvasElement) =>
      new Promise<number>((done) => {
        const ctx = el.getContext("2d")!;
        let last = 0;
        let changes = 0;
        const end = performance.now() + 5000;
        const tick = () => {
          const { data } = ctx.getImageData(
            0,
            0,
            Math.min(el.width, 640),
            Math.min(el.height, 400),
          );
          let h = 0;
          for (let i = 0; i < data.length; i += 4 * 13)
            h = (h * 31 + data[i]) | 0;
          if (h !== last) changes++;
          last = h;
          if (performance.now() < end) requestAnimationFrame(tick);
          else done(changes / 5);
        };
        requestAnimationFrame(tick);
      }),
  );
  return { updatesPerSecond, inputLatencyMs: [] };
}

async function inputLatency(page: Page, samples: number): Promise<number[]> {
  const out: number[] = [];
  for (let i = 0; i < samples; i++) {
    const waiter = canvas(page).evaluate(
      (el: HTMLCanvasElement) =>
        new Promise<number>((done) => {
          const ctx = el.getContext("2d")!;
          const read = () => {
            const { data } = ctx.getImageData(
              0,
              0,
              Math.min(el.width, 760),
              Math.min(el.height, 500),
            );
            let h = 0;
            for (let j = 0; j < data.length; j += 4 * 5)
              h = (h * 31 + data[j]) | 0;
            return h;
          };
          const start = read();
          const t0 = performance.now();
          (window as unknown as { __probeStart: number }).__probeStart = t0;
          const tick = () => {
            if (read() !== start) done(performance.now() - t0);
            else if (performance.now() - t0 > 3000) done(-1);
            else requestAnimationFrame(tick);
          };
          requestAnimationFrame(tick);
        }),
    );
    await page.keyboard.press(i % 2 ? "Backspace" : "x");
    out.push(Math.round(await waiter));
    await page.waitForTimeout(300);
  }
  return out;
}

async function soak(
  page: Page,
  protocol: LiveProtocol,
  service: string,
  label: string,
) {
  test.setTimeout((soakSeconds + 180) * 1000);
  const conn = await createLiveConnection(page, protocol);
  const bytes = await countWebSocketBytes(page);
  await openConnection(page, conn.name);
  await expectPaintedCanvas(page);
  await clickRemote(page, 300, 200);
  await viewport(page).focus();
  const latencyMs = await inputLatency(page, 10);
  onTarget(
    service,
    "DISPLAY=:0 nohup xterm -geometry 110x45+0+0 -e sh -c 'while :; do ls -lR /usr; done' >/dev/null 2>&1 & echo $! > /tmp/live-soak.pid",
  );
  await page.waitForTimeout(2000);
  const pid = serverPid();
  const start = sampleServer(pid);
  const startBytes = bytes();
  const series: Array<{ t: number; rssMB: number; cpu: number }> = [];
  let peakRss = start.rssMB;
  for (let t = 15; t <= soakSeconds; t += 15) {
    await page.waitForTimeout(15_000);
    const s = sampleServer(pid);
    peakRss = Math.max(peakRss, s.rssMB);
    series.push({
      t,
      rssMB: s.rssMB,
      cpu: Math.round((s.cpuSeconds - start.cpuSeconds) * 10) / 10,
    });
  }
  const end = sampleServer(pid);
  const responsiveness = await measureResponsiveness(page);
  const heap = await measureHeap(page);
  onTarget(
    service,
    "kill $(cat /tmp/live-soak.pid) 2>/dev/null; rm -f /tmp/live-soak.pid; true",
  );
  const totalBytes = bytes() - startBytes;
  const result = {
    protocol: label,
    seconds: soakSeconds,
    serverCpuPercent:
      Math.round(((end.cpuSeconds - start.cpuSeconds) / soakSeconds) * 1000) /
      10,
    serverRssStartMB: start.rssMB,
    serverRssEndMB: end.rssMB,
    serverRssPeakMB: peakRss,
    serverThreads: end.threads,
    bandwidthKBps: Math.round(totalBytes / 1024 / soakSeconds),
    totalMB: megabytes(totalBytes),
    updatesPerSecond: responsiveness.updatesPerSecond,
    inputLatencyMs: latencyMs,
    browserHeapMB: megabytes(heap.usedBytes),
    series,
  };
  writeFileSync(
    screenPath(`soak-${label}.json`),
    JSON.stringify(result, null, 2),
  );
  console.log("SOAK", JSON.stringify({ ...result, series: undefined }));
  await expect(main(page).locator("canvas").first()).toBeVisible();
}

test("vnc soak: server CPU, RSS and bandwidth under constant screen activity", async ({
  page,
}) => {
  await soak(page, "vnc", "vnc", "vnc");
});

test("rdp soak: server CPU, RSS and bandwidth under constant screen activity", async ({
  page,
}) => {
  await soak(page, "rdpNla", "rdp-nla", "rdp");
});

test("vnc: browser heap stays flat over 20 connect and disconnect cycles", async ({
  page,
}) => {
  test.setTimeout(600_000);
  const conn = await createLiveConnection(page, "vnc");
  await openConnection(page, conn.name);
  await expectPaintedCanvas(page);
  const heaps: number[] = [];
  for (let i = 0; i < 20; i++) {
    await main(page).getByRole("button", { name: "Disconnect" }).click();
    await main(page)
      .getByRole("button", { name: "Connect", exact: true })
      .click();
    await expectPaintedCanvas(page);
    if (i === 0 || i === 9 || i === 19)
      heaps.push(megabytes((await measureHeap(page)).usedBytes));
  }
  const pid = serverPid();
  const server = sampleServer(pid);
  const result = {
    heapAfterCycleMB: { 1: heaps[0], 10: heaps[1], 20: heaps[2] },
    serverRssMB: server.rssMB,
    serverThreads: server.threads,
  };
  writeFileSync(
    screenPath("heap-cycles-vnc.json"),
    JSON.stringify(result, null, 2),
  );
  console.log("HEAP", JSON.stringify(result));
  expect(heaps[2] - heaps[0]).toBeLessThan(15);
});
