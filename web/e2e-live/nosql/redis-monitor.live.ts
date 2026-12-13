import { docker, targetContainer } from "../docker";
import { expect, main, test } from "../smoke";
import {
  logViewport,
  measureFrames,
  shot,
  smoothness,
  SMOOTH_MAX_BUSY_SHARE,
  SMOOTH_WORST_FRAME_MS,
} from "../observability";

test("redis monitor streams timestamped commands under load", async ({
  page,
  connectLive,
}) => {
  await connectLive("redis");
  await main(page).getByRole("tab", { name: "Monitor" }).click();
  const viewport = logViewport(page);
  await expect(viewport.getByText(/MONITOR started/)).toBeVisible({
    timeout: 20_000,
  });

  docker(
    "exec",
    "-d",
    targetContainer("redis"),
    "redis-benchmark",
    "-q",
    "-n",
    "200000",
    "-c",
    "20",
    "-t",
    "set,get",
  );
  await expect(viewport.getByText(/"SET"|"GET"/).first()).toBeVisible({
    timeout: 20_000,
  });
  const windowMs = 4000;
  const frames = smoothness(await measureFrames(page, windowMs), windowMs);
  console.log("redis monitor frames", JSON.stringify(frames));
  test.info().annotations.push({
    type: "frames",
    description: JSON.stringify(frames),
  });
  expect(frames.worstFrameMs).toBeLessThan(SMOOTH_WORST_FRAME_MS);
  expect(frames.busyShare).toBeLessThan(SMOOTH_MAX_BUSY_SHARE);
  await expect(
    viewport.locator('[data-test="log-time"]').first(),
  ).toBeVisible();
  await shot(page, "redis-monitor-load");
});
