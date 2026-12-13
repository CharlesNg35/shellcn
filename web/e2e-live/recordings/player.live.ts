import type { Locator, Page } from "@playwright/test";
import { a11yViolations } from "../a11y";
import { measureDom, measureHeap, megabytes } from "../heap";
import { recordDesktop, recordTerminal } from "../recordings";
import { liveShot } from "../screens";
import { expect, test } from "../smoke";

function row(page: Page, connectionName: string): Locator {
  return page.getByRole("row").filter({ hasText: connectionName });
}

function player(page: Page): Locator {
  return page.getByRole("dialog");
}

async function openPlayer(page: Page, connectionName: string): Promise<void> {
  await page.goto("/recordings");
  await row(page, connectionName)
    .getByRole("button", { name: /^Play/ })
    .click();
  await expect(player(page)).toBeVisible();
}

function speed(page: Page): Locator {
  return player(page).getByRole("group", { name: "Playback speed" });
}

// The dialog moves focus once its opening transition ends, so focus is
// asserted after it has had time to, not straight after the click.
async function settle(page: Page): Promise<void> {
  await page.waitForTimeout(800);
}

function playerFocusTarget(page: Page): Locator {
  return player(page).locator("[autofocus]");
}

function download(page: Page): Locator {
  return player(page).getByRole("button", { name: /Download/ });
}

async function elapsedSeconds(page: Page): Promise<number> {
  const text =
    (await player(page).locator(".ap-time-elapsed").textContent()) ?? "0:00";
  const [m, s] = text.trim().split(":").map(Number);
  return m * 60 + s;
}

// The slot's store keeps recordings from earlier runs, so the empty state is
// served rather than assumed.
async function serveEmptyList(page: Page): Promise<void> {
  await page.route("**/api/recordings?**", (route) =>
    route.fulfill({ status: 200, json: [] }),
  );
}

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

test("recordings: a desktop recording plays, seeks and changes speed", async ({
  page,
}) => {
  test.setTimeout(240_000);
  const rec = await recordDesktop(page, 6);
  await openPlayer(page, rec.connectionName);
  const video = player(page).locator("video");
  await expect(video).toBeVisible();
  await settle(page);
  await expect(video).toBeFocused();
  await expect
    .poll(() => video.evaluate((v: HTMLVideoElement) => v.readyState), {
      timeout: 15_000,
    })
    .toBeGreaterThanOrEqual(1);
  await video.evaluate((v: HTMLVideoElement) => v.play());
  await expect
    .poll(() => video.evaluate((v: HTMLVideoElement) => v.currentTime))
    .toBeGreaterThan(0.5);
  await speed(page).getByRole("button", { name: "2x" }).click();
  await expect(speed(page).getByRole("button", { name: "2x" })).toHaveAttribute(
    "aria-pressed",
    "true",
  );
  expect(await video.evaluate((v: HTMLVideoElement) => v.playbackRate)).toBe(2);
  await video.evaluate((v: HTMLVideoElement) => {
    v.currentTime = 0;
  });
  await expect
    .poll(() => video.evaluate((v: HTMLVideoElement) => v.currentTime))
    .toBeLessThan(2);
  await expect(
    a11yViolations(page, { include: '[role="dialog"]' }),
  ).resolves.toEqual([]);
  await liveShot(page, "recordings-desktop-playing");
});

test("recordings: a desktop recording that cannot be loaded keeps focus in the dialog through Retry", async ({
  page,
  issues,
}) => {
  test.setTimeout(240_000);
  issues.allow(/404|Failed to load resource/);
  const rec = await recordDesktop(page, 3);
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
  await expect(download(page)).toBeDisabled();
  await liveShot(page, "recordings-desktop-error");

  fail = false;
  await page.keyboard.press("Enter");
  await expect(alert).toBeHidden();
  const video = player(page).locator("video");
  await settle(page);
  await expect(video).toBeFocused();
  await expect
    .poll(() => video.evaluate((v: HTMLVideoElement) => v.readyState), {
      timeout: 15_000,
    })
    .toBeGreaterThanOrEqual(1);
});
