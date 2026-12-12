import { a11yViolations } from "../a11y";
import { disconnectNetwork, reconnectNetwork, waitHealthy } from "../faults";
import { measureHeap, megabytes } from "../heap";
import { probeServer } from "../server";
import { expect, main, test } from "../smoke";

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
  test
    .info()
    .annotations.push(
      { type: "heap", description: `${megabytes(heap.usedBytes)} MB` },
      { type: "server-rss", description: `${megabytes(server.rssBytes)} MB` },
      { type: "a11y", description: JSON.stringify(violations) },
    );
});

test("harness: a dropped target network surfaces and recovers", async ({
  page,
  connectLive,
  issues,
}) => {
  issues.allow(/Failed to load resource/);
  await connectLive("ssh");
  disconnectNetwork("ssh");
  try {
    await expect(
      page.getByRole("application", { name: "Terminal session" }),
    ).toBeVisible();
  } finally {
    reconnectNetwork("ssh");
    await waitHealthy("ssh");
  }
  await page.reload();
  await expect(main(page)).toBeVisible();
});
