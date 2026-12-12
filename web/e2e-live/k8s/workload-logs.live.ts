import { docker, targetContainer } from "../docker";
import { logViewport, shot } from "../observability";
import { expandTree, expect, grid, main, openTreeItem, test } from "../smoke";

function scaleLogger(replicas: number): void {
  docker(
    "exec",
    targetContainer("k3s"),
    "kubectl",
    "-n",
    "live",
    "scale",
    "deploy/live-logger",
    `--replicas=${replicas}`,
  );
}

test("a workload scaled to zero waits for pods without looping, then follows them again", async ({
  page,
  connectLive,
}) => {
  test.setTimeout(300_000);
  const opened: string[] = [];
  page.on("websocket", (ws) => {
    if (ws.url().includes("logs")) opened.push(ws.url());
  });
  try {
    await connectLive("kubernetes");
    await expandTree(page, ["Workloads"]);
    await openTreeItem(page, "Deployments");
    const row = grid(page)
      .getByRole("row")
      .filter({ hasText: "live-logger" })
      .first();
    await expect(row).toBeVisible({ timeout: 30_000 });
    await row.click();
    await main(page).getByRole("tab", { name: "Logs", exact: true }).click();
    const viewport = logViewport(page);
    await expect(
      viewport.locator('[data-test="log-text"]').filter({
        hasText: "live log line",
      }),
    ).not.toHaveCount(0, { timeout: 60_000 });

    scaleLogger(0);
    const label = main(page).locator('[data-test="stream-status-label"]');
    await expect(label).toHaveText(
      "Log ended — waiting for the source to restart",
      { timeout: 90_000 },
    );
    const before = opened.length;
    await page.waitForTimeout(30_000);
    // Restart polls at 2, 5, 10 and 20 s, never one a second.
    expect(opened.length - before).toBeLessThanOrEqual(5);
    await expect(
      viewport
        .locator('[data-test="log-system"]')
        .filter({ hasText: "No pods found" }),
    ).toHaveCount(1);
    await shot(page, "logs-workload-scaled-to-zero");

    scaleLogger(1);
    await expect(label).toHaveCount(0, { timeout: 120_000 });
    // The new pod's lines push the marks out of view; notices pass every
    // filter, so filter the lines away.
    await main(page)
      .locator('[data-test="log-filter"]:visible')
      .fill("no line has this text");
    await expect(
      viewport.locator('[data-test="log-system"]').filter({
        hasText: "stream resumed",
      }),
    ).not.toHaveCount(0);
    await shot(page, "logs-workload-scaled-back");
  } finally {
    scaleLogger(1);
  }
});
