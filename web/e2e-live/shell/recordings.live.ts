import { a11yViolations } from "../a11y";
import { measureDom, measureHeap, megabytes } from "../heap";
import { recordTerminal } from "../recordings";
import {
  announced,
  download,
  elapsedSeconds,
  expectControlsOnScreen,
  openPlayer,
  player,
  playerFocusTarget,
  row,
  serveEmptyList,
  settle,
  speed,
} from "../recordings-player-helpers";
import { liveShot } from "../screens";
import { expect, test } from "../smoke";

test("recordings: the empty list says so and passes axe", async ({ page }) => {
  await serveEmptyList(page);
  await page.goto("/recordings");
  await expect(page.getByText("No recordings yet.")).toBeVisible();
  await expect(a11yViolations(page)).resolves.toEqual([]);
  await liveShot(page, "recordings-empty");
});

test("recordings: a failed listing offers a retry", async ({
  page,
  issues,
}) => {
  issues.allow(/500|Failed to load resource/);
  let fail = true;
  await page.route("**/api/recordings?**", (route) =>
    fail
      ? route.fulfill({ status: 500, body: '{"error":"boom"}' })
      : route.fulfill({ status: 200, json: [] }),
  );
  await page.goto("/recordings");
  const retry = page.getByRole("button", { name: /Retry/ });
  await expect(retry).toBeVisible();
  // The page shows the failure in place; the app-wide toast does not repeat it.
  await page.waitForTimeout(500);
  await expect(page.getByText("Something went wrong")).toHaveCount(0);
  await expect(page.getByRole("button", { name: /unread/ })).toHaveCount(0);
  await liveShot(page, "recordings-list-error");
  fail = false;
  await retry.click();
  await expect(page.getByText("No recordings yet.")).toBeVisible();
});

test("recordings: a terminal recording plays, seeks, changes speed and is keyboard operable", async ({
  page,
}) => {
  test.setTimeout(240_000);
  const rec = await recordTerminal(page, [
    "echo hello-recording",
    "for i in $(seq 1 40); do echo tick-$i; sleep 0.25; done",
    "echo goodbye-recording",
  ]);
  await openPlayer(page, rec.connectionName);
  await expect(player(page).locator(".ap-player")).toBeVisible({
    timeout: 10_000,
  });
  await expect(player(page)).toContainText(/\d+:\d\d/);
  await expect(
    player(page).getByRole("link", { name: /Download/ }),
  ).toBeVisible();

  // Keyboard: the player still has focus once the dialog has settled, so
  // Space plays it.
  await settle(page);
  await expect(playerFocusTarget(page)).toBeFocused();
  await page.keyboard.press("Space");
  await expect(player(page).locator(".ap-term")).toContainText(
    "hello-recording",
    { timeout: 10_000 },
  );
  await expect.poll(() => elapsedSeconds(page)).toBeGreaterThan(0);

  // Seek: 5 jumps to 50%.
  await page.keyboard.press("5");
  await expect.poll(() => elapsedSeconds(page)).toBeGreaterThanOrEqual(4);

  // Speed by keyboard: the chosen speed keeps focus while the player is
  // recreated at the new rate.
  const faster = speed(page).getByRole("button", { name: "1.5x" });
  await faster.focus();
  await page.keyboard.press("Space");
  await expect(faster).toHaveAttribute("aria-pressed", "true");
  await settle(page);
  await expect(faster).toBeFocused();

  // Speed: 2x keeps the position and keeps playing.
  const before = await elapsedSeconds(page);
  await speed(page).getByRole("button", { name: "2x" }).click();
  await expect(speed(page).getByRole("button", { name: "2x" })).toHaveAttribute(
    "aria-pressed",
    "true",
  );
  await expect.poll(() => elapsedSeconds(page)).toBeGreaterThanOrEqual(before);
  await expect(player(page).locator(".ap-term")).toContainText(
    "goodbye-recording",
    { timeout: 30_000 },
  );

  await expect(
    a11yViolations(page, { include: '[role="dialog"]' }),
  ).resolves.toEqual([]);
  await liveShot(page, "recordings-terminal-playing");
  await page.keyboard.press("Escape");
  await expect(player(page)).toBeHidden();
  await expect(
    row(page, rec.connectionName).getByRole("button", { name: /^Play/ }),
  ).toBeFocused();
});

test("recordings: a terminal recording pauses, resumes, jumps to either end, says so to a screen reader and fits any window", async ({
  page,
}) => {
  test.setTimeout(240_000);
  const rec = await recordTerminal(page, [
    "for i in $(seq 1 40); do echo tick-$i; sleep 0.5; done",
  ]);
  await openPlayer(page, rec.connectionName);
  const region = player(page).getByRole("region", {
    name: `Terminal recording of ${rec.connectionName}`,
  });
  await expect(region).toBeVisible();
  await settle(page);
  await expect(playerFocusTarget(page)).toBeFocused();

  await page.keyboard.press("Space");
  await expect(announced(page)).toHaveText("Playing");
  await expect.poll(() => elapsedSeconds(page)).toBeGreaterThanOrEqual(2);
  await page.keyboard.press("Space");
  await expect(announced(page)).toHaveText(/^Paused at \d+s$/);
  const pausedAt = await elapsedSeconds(page);
  await page.waitForTimeout(1_500);
  expect(await elapsedSeconds(page)).toBe(pausedAt);
  await page.keyboard.press("Space");
  await expect(announced(page)).toHaveText("Playing");
  await expect.poll(() => elapsedSeconds(page)).toBeGreaterThan(pausedAt);

  await page.keyboard.press("End");
  await expect(announced(page)).toHaveText("Ended");
  await expect(player(page).locator(".ap-term")).toContainText("tick-40");
  const end = await elapsedSeconds(page);
  expect(end).toBeGreaterThanOrEqual(19);
  await liveShot(page, "recordings-terminal-ended");
  await page.keyboard.press("Home");
  await expect.poll(() => elapsedSeconds(page)).toBe(0);

  await expectControlsOnScreen(page);
  await page.setViewportSize({ width: 1024, height: 600 });
  await liveShot(page, "recordings-terminal-short-window");
  await page.setViewportSize({ width: 390, height: 844 });
  await liveShot(page, "recordings-terminal-narrow");
  await page.setViewportSize({ width: 1440, height: 900 });
  await expect(
    a11yViolations(page, { include: '[role="dialog"]' }),
  ).resolves.toEqual([]);
});

test("recordings: a recording that cannot be loaded says so and offers a retry", async ({
  page,
  issues,
}) => {
  test.setTimeout(180_000);
  issues.allow(/404|Failed to load resource/);
  const rec = await recordTerminal(page, ["echo broken-recording"]);
  let fail = true;
  await page.route(`**/api/recordings/${rec.recordingId}/content**`, (route) =>
    fail ? route.fulfill({ status: 404, body: "gone" }) : route.continue(),
  );
  await openPlayer(page, rec.connectionName);
  const alert = player(page).getByRole("alert");
  await expect(alert).toContainText(/could not be loaded/i, {
    timeout: 10_000,
  });
  const retry = player(page).getByRole("button", { name: /Retry/ });
  await settle(page);
  await expect(retry).toBeFocused();
  await expect(speed(page).getByRole("button", { name: "2x" })).toBeDisabled();
  await expect(download(page)).toBeDisabled();
  await liveShot(page, "recordings-terminal-error");

  // A retry that fails again leaves focus on Retry, inside the dialog.
  await page.keyboard.press("Enter");
  await expect(alert).toContainText(/could not be loaded/i);
  await settle(page);
  await expect(retry).toBeFocused();

  fail = false;
  await page.keyboard.press("Enter");
  await expect(alert).toBeHidden();
  await expect(player(page).locator(".ap-player")).toBeVisible();
  await settle(page);
  await expect(playerFocusTarget(page)).toBeFocused();
  await expect(
    player(page).getByRole("link", { name: /Download/ }),
  ).toBeVisible();
});

test("recordings: a long terminal recording opens quickly and the player leaks nothing", async ({
  page,
}) => {
  test.setTimeout(300_000);
  const rec = await recordTerminal(page, [
    "seq 1 150000",
    "for i in $(seq 1 60); do echo line-$i-$(date +%s%N); sleep 0.1; done",
  ]);
  const meta = await (
    await page.request.get(`/api/recordings/${rec.recordingId}`)
  ).json();
  await page.goto("/recordings");
  const opens: number[] = [];
  const nodes: number[] = [];
  let baseline = await measureHeap(page);
  let baseDom = await measureDom(page);
  // The first open loads the player's code and styles once; the baseline is
  // taken after it, so only what each open leaves behind counts.
  for (let i = 0; i < 6; i += 1) {
    if (i === 1) {
      baseline = await measureHeap(page);
      baseDom = await measureDom(page);
    }
    const t0 = Date.now();
    await row(page, rec.connectionName)
      .getByRole("button", { name: /^Play/ })
      .click();
    await expect(player(page).locator(".ap-time-remaining")).toContainText(
      /\d/,
      { timeout: 30_000 },
    );
    opens.push(Date.now() - t0);
    await page.keyboard.press("Space");
    await page.waitForTimeout(1_000);
    await page.keyboard.press("Escape");
    await expect(player(page)).toBeHidden();
    nodes.push((await measureDom(page)).nodes);
  }
  const after = await measureHeap(page);
  const afterDom = await measureDom(page);
  const grown = megabytes(after.usedBytes - baseline.usedBytes);
  console.log(
    `long recording ${megabytes(meta.size)} MB, ${Math.round(meta.durationMs / 1000)} s: open-to-ready ${JSON.stringify(opens)} ms; heap ${megabytes(baseline.usedBytes)} -> ${megabytes(after.usedBytes)} MB; nodes ${baseDom.nodes} -> ${afterDom.nodes}; listeners ${baseDom.listeners} -> ${afterDom.listeners}; nodes per open ${JSON.stringify(nodes)}`,
  );
  expect(Math.max(...opens.slice(1))).toBeLessThan(5_000);
  expect(grown).toBeLessThan(15);
  expect(afterDom.nodes - baseDom.nodes).toBeLessThan(300);
});
