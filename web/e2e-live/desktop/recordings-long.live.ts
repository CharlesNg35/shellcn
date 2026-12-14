import type { CDPSession, Page } from "@playwright/test";
import { recordDesktop, recordTerminal } from "../recordings";
import {
  openPlayer,
  player,
  playerFocusTarget,
  settle,
} from "../recordings-player-helpers";
import { liveShot } from "../screens";
import { expect, test } from "../smoke";

// Records a terminal and a desktop for LIVE_LONG_RECORDING_MIN minutes each,
// at the same time, then plays both back while sampling the page's CPU and
// heap. Opt-in: it takes as long as the recordings.
const minutes = Number(process.env.LIVE_LONG_RECORDING_MIN ?? 0);

interface Sample {
  cpu: number;
  heapMB: number;
}

async function metrics(cdp: CDPSession): Promise<Record<string, number>> {
  const { metrics } = (await cdp.send("Performance.getMetrics")) as {
    metrics: { name: string; value: number }[];
  };
  return Object.fromEntries(metrics.map((m) => [m.name, m.value]));
}

// CPU is main-thread task time over wall time for each window.
async function sampleWhilePlaying(
  page: Page,
  seconds: number,
): Promise<Sample[]> {
  const cdp = await page.context().newCDPSession(page);
  await cdp.send("Performance.enable");
  const samples: Sample[] = [];
  let last = await metrics(cdp);
  for (let i = 0; i < seconds / 10; i += 1) {
    await page.waitForTimeout(10_000);
    const now = await metrics(cdp);
    samples.push({
      cpu:
        Math.round(
          ((now.TaskDuration - last.TaskDuration) /
            (now.Timestamp - last.Timestamp)) *
            1000,
        ) / 10,
      heapMB: Math.round(now.JSHeapUsedSize / 1024 / 102.4) / 10,
    });
    last = now;
  }
  await cdp.detach();
  return samples;
}

function summary(samples: Sample[]) {
  const cpu = samples.map((s) => s.cpu);
  const heap = samples.map((s) => s.heapMB);
  return {
    cpuAvg: Math.round((cpu.reduce((a, b) => a + b, 0) / cpu.length) * 10) / 10,
    cpuMax: Math.max(...cpu),
    heapFirst: heap[0],
    heapLast: heap.at(-1)!,
    heapMax: Math.max(...heap),
  };
}

test("recordings: a long terminal and desktop recording play back, seek and end without climbing CPU or memory", async ({
  page,
}) => {
  test.skip(!minutes, "set LIVE_LONG_RECORDING_MIN to run");
  test.setTimeout((minutes * 60 + 900) * 1_000);
  const seconds = minutes * 60;

  const shellPage = await page.context().newPage();
  const terminal = recordTerminal(
    shellPage,
    [
      `for i in $(seq 1 ${seconds}); do echo "tick-$i $(date +%T)"; [ $((i % 60)) -eq 0 ] && seq 1 2000; sleep 1; done`,
    ],
    (seconds + 300) * 1_000,
  );
  const desktop = recordDesktop(page, seconds, "vnc", async () => {
    const canvas = page.getByRole("main").locator("canvas").first();
    const box = (await canvas.boundingBox())!;
    await page.mouse.click(box.x + box.width * 0.2, box.y + box.height * 0.25);
    await page.keyboard.type("while true; do date; sleep 1; done");
    await page.keyboard.press("Enter");
  });
  const [term, desk] = await Promise.all([terminal, desktop]);
  await shellPage.close();

  const report: Record<string, unknown> = {};
  for (const [kind, rec] of [
    ["terminal", term],
    ["desktop", desk],
  ] as const) {
    const meta = await (
      await page.request.get(`/api/recordings/${rec.recordingId}`)
    ).json();
    const t0 = Date.now();
    await openPlayer(page, rec.connectionName);
    const ready =
      kind === "terminal"
        ? player(page).locator(".ap-time-remaining")
        : player(page).locator("video");
    if (kind === "terminal") {
      await expect(ready).toContainText(/\d/, { timeout: 60_000 });
    } else {
      await expect
        .poll(() => ready.evaluate((v: HTMLVideoElement) => v.duration), {
          timeout: 60_000,
        })
        .toBeGreaterThan(seconds - 30);
    }
    const openMs = Date.now() - t0;
    await settle(page);
    await page.keyboard.press("Space");
    const atOne = await sampleWhilePlaying(page, 60);
    await player(page).getByRole("button", { name: "2x" }).click();
    const atTwo = await sampleWhilePlaying(page, 60);
    // Seeking deep into the recording and to its end stays responsive.
    const seekStart = Date.now();
    if (kind === "terminal") {
      await playerFocusTarget(page).focus();
      await page.keyboard.press("5");
      await page.keyboard.press("End");
      await expect(player(page).getByRole("status")).toHaveText("Ended", {
        timeout: 30_000,
      });
    } else {
      await ready.focus();
      await page.keyboard.press("End");
      await expect
        .poll(() => ready.evaluate((v: HTMLVideoElement) => v.ended), {
          timeout: 30_000,
        })
        .toBe(true);
    }
    const seekMs = Date.now() - seekStart;
    console.log(
      `LONG-RECORDING ${kind} ${JSON.stringify({ openMs, seekMs, play1x: summary(atOne), play2x: summary(atTwo) })}`,
    );
    await liveShot(page, `recordings-long-${kind}-ended`);
    await page.keyboard.press("Escape");
    await expect(player(page)).toBeHidden();
    report[kind] = {
      durationS: Math.round(meta.durationMs / 1000),
      sizeMB: Math.round(meta.size / 1024 / 102.4) / 10,
      openMs,
      seekEndMs: seekMs,
      play1x: summary(atOne),
      play2x: summary(atTwo),
    };
    expect(meta.durationMs).toBeGreaterThan((seconds - 60) * 1_000);
    expect(openMs).toBeLessThan(15_000);
    expect(seekMs).toBeLessThan(15_000);
    expect(summary(atTwo).cpuAvg).toBeLessThan(60);
    expect(summary(atTwo).heapLast - summary(atOne).heapFirst).toBeLessThan(50);
  }
  console.log(`LONG-RECORDING ${JSON.stringify(report)}`);
});
