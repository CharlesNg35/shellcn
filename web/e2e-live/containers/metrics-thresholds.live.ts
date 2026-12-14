import { ensure, IMAGE } from "./logTargets";
import { expect, main, test } from "../smoke";
import { setTheme } from "../snap";
import { openContainerTab, shot } from "../observability";

// Holds 57 MiB in shared memory: 90% of a 64 MiB limit, past the warning.
const HOLD = "head -c 57m /dev/zero > /dev/shm/hold; sleep 3600";

test("memory reads against the container limit, with thresholds labelled by meaning", async ({
  page,
  connectLive,
}) => {
  test.setTimeout(240_000);
  const shm = ["--shm-size", "100m", IMAGE, "sh", "-c", HOLD];
  ensure("docker", "live-memcap", [
    "--memory",
    "64m",
    "--memory-swap",
    "64m",
    ...shm,
  ]);
  ensure("docker", "live-nolimit", shm);
  await connectLive("docker");

  for (const [name, limited] of [
    ["live-memcap", true],
    ["live-nolimit", false],
  ] as const) {
    await test.step(name, async () => {
      await openContainerTab(page, name, "Stats");
      const memory = main(page)
        .locator("[data-test=metrics-chart]")
        .filter({ has: page.locator('[role=img][aria-label^="Memory"]') })
        .first();
      const value = memory.locator("[data-test=metrics-legend-item]").first();
      await expect(value).toContainText(/MiB/, { timeout: 30_000 });
      if (limited) {
        await expect(value).toContainText(/of 64\.0 MiB \((8[5-9]|9\d)%\)/);
        await expect(memory.locator("[role=img]")).toHaveAttribute(
          "aria-label",
          /^Memory\. [^;]*of 64\.0 MiB \(\d+%\), past the (warning|critical) threshold$/,
        );
      } else {
        await expect(value).not.toContainText(" of ");
      }
      await memory.scrollIntoViewIfNeeded();
      await page.waitForTimeout(3000);
      await shot(memory, `thresholds-${name}`);
      await setTheme(page, "dark");
      await shot(memory, `thresholds-${name}-dark`);
      await setTheme(page, "light");
    });
  }
});
