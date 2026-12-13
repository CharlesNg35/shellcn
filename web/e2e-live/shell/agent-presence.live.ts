import { docker, slotLabel } from "../docker";
import { liveShot } from "../screens";
import { expect, main, test } from "../smoke";

const OFFLINE = "The agent for this connection is offline";

function agentContainer(): string {
  const ids = docker(
    "ps",
    "-q",
    "--filter",
    `label=${slotLabel}`,
    "--filter",
    "name=-agent-server_monitor-",
  )
    .trim()
    .split("\n")
    .filter(Boolean);
  expect(ids, "one running server monitor agent").toHaveLength(1);
  return ids[0];
}

test("a lost agent reads as such in the header and the metric cells, and both recover together", async ({
  page,
  connectLive,
}) => {
  test.setTimeout(240_000);
  await page.setViewportSize({ width: 1440, height: 900 });
  await connectLive("server_monitor");
  const pill = main(page).locator('[data-test="agent-offline"]');
  const notes = main(page).getByText(OFFLINE);
  const staleCaptions = main(page).locator('[data-test="stale-caption"]');
  await expect(
    main(page).locator('[data-test="object-detail-facts"]'),
  ).toBeVisible({ timeout: 20_000 });
  await expect(pill).toHaveCount(0);
  await expect(main(page).locator("[data-stale]")).toHaveCount(0);

  const agent = agentContainer();
  docker("stop", agent);
  try {
    await expect(pill).toHaveText("Agent offline", { timeout: 45_000 });
    await expect(notes.first()).toBeVisible({ timeout: 30_000 });
    await expect(staleCaptions.first()).toContainText("Last seen");
    await expect(main(page).locator("[data-stale]").first()).toBeVisible();
    // Long enough for the metrics backoff to reach its 30 s cap, so recovery
    // below proves the retry is driven by presence, not by the next attempt.
    await page.waitForTimeout(35_000);
    await liveShot(page, "agent-offline-1440");
    await page.setViewportSize({ width: 1024, height: 768 });
    await expect(pill).toBeVisible();
    await liveShot(page, "agent-offline-1024");
  } finally {
    docker("start", agent);
  }

  await expect(pill).toHaveCount(0, { timeout: 45_000 });
  const back = Date.now();
  await expect(notes).toHaveCount(0, { timeout: 10_000 });
  expect(Date.now() - back).toBeLessThan(10_000);
  await expect(staleCaptions).toHaveCount(0);
  await expect(main(page).locator("[data-stale]")).toHaveCount(0);
  await page.setViewportSize({ width: 1440, height: 900 });
  await liveShot(page, "agent-back-1440");
});
