import { a11yViolations } from "../a11y";
import { disconnectNetwork, reconnectNetwork, waitHealthy } from "../faults";
import { openConnection } from "../fixtures";
import { measureHeap, megabytes } from "../heap";
import { fast3g, throttle } from "../network";
import { startPerf } from "../perf";
import { probeServer } from "../server";
import { snap } from "../snap";
import {
  expect,
  main,
  terminalShows,
  test,
  typeInTerminal,
  waitForPrompt,
} from "../smoke";

test("harness: heap, server and a11y probes return live readings", async ({
  page,
}) => {
  await page.goto("/");
  await expect(
    page.getByRole("button", { name: "Add connection" }),
  ).toBeVisible();

  const heap = await measureHeap(page);
  expect(heap.usedBytes).toBeGreaterThan(0);

  const server = await probeServer();
  expect(server.rssBytes).toBeGreaterThan(0);
  expect(server.threads).toBeGreaterThan(0);
  expect(Object.keys(server.metrics)).toContain("shellcn_sessions_open");

  const violations = await a11yViolations(page, { include: "main" });

  const restoreNetwork = await throttle(page, fast3g);
  await page.reload();
  await expect(
    page.getByRole("button", { name: "Add connection" }),
  ).toBeVisible({ timeout: 60_000 });
  await restoreNetwork();
  const stopPerf = await startPerf(page);
  await snap(page, "home");
  await page.waitForTimeout(1_500);
  const perf = await stopPerf();
  expect(perf.fpsAvg).toBeGreaterThan(0);
  expect(perf.heapUsedBytes).toBeGreaterThan(0);

  test
    .info()
    .annotations.push(
      { type: "heap", description: `${megabytes(heap.usedBytes)} MB` },
      { type: "server-rss", description: `${megabytes(server.rssBytes)} MB` },
      { type: "a11y", description: JSON.stringify(violations) },
      { type: "perf", description: JSON.stringify(perf) },
    );
});

test("harness: a dropped target network surfaces and recovers", async ({
  page,
  connectLive,
  issues,
}) => {
  issues.allow(/Failed to load resource/);
  const conn = await connectLive("ssh");
  await waitForPrompt(page);

  disconnectNetwork("ssh");
  try {
    const lost = main(page)
      .locator('[data-test="terminal-status"]')
      .filter({ hasText: /^(Disconnected|Connection lost|Reconnecting)/ });
    const connectAgain = main(page).getByRole("button", {
      name: "Connect",
      exact: true,
    });
    await expect(lost.or(connectAgain).first()).toBeVisible({
      timeout: 90_000,
    });
  } finally {
    reconnectNetwork("ssh");
    await waitHealthy("ssh");
  }

  await page.reload();
  await openConnection(page, conn.name);
  await waitForPrompt(page);
  await typeInTerminal(page, "echo recovered-$((7*6))");
  await terminalShows(page, "recovered-42");
});
