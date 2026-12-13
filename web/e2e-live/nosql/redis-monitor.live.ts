import { docker, targetContainer } from "../docker";
import { expect, main, test } from "../smoke";
import { logViewport, measureFrames, shot } from "../observability";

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
  const frames = await measureFrames(page, 4000);
  console.log("redis monitor frames", JSON.stringify(frames));
  expect(frames.fps).toBeGreaterThan(30);
  await expect(
    viewport.locator('[data-test="log-time"]').first(),
  ).toBeVisible();
  await shot(page, "redis-monitor-load");
});
