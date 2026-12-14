import { a11yViolations } from "../a11y";
import { recordDesktop } from "../recordings";
import {
  download,
  expectControlsOnScreen,
  openPlayer,
  player,
  settle,
  speed,
} from "../recordings-player-helpers";
import { liveShot } from "../screens";
import { expect, test } from "../smoke";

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

for (const protocol of ["vnc", "rdp"] as const) {
  test(`recordings: a ${protocol} recording pauses, resumes and jumps to either end by keyboard and fits any window`, async ({
    page,
  }) => {
    test.setTimeout(240_000);
    const rec = await recordDesktop(page, 12, protocol);
    await openPlayer(page, rec.connectionName);
    const media = player(page).locator("video");
    await expect(media).toHaveAttribute(
      "aria-label",
      `Desktop recording of ${rec.connectionName}`,
    );
    await settle(page);
    await expect(media).toBeFocused();
    const state = () =>
      media.evaluate((v: HTMLVideoElement) => ({
        t: v.currentTime,
        d: v.duration,
        paused: v.paused,
        ended: v.ended,
      }));
    await expect.poll(async () => (await state()).d).toBeGreaterThan(10);

    await page.keyboard.press("Space");
    await expect.poll(async () => (await state()).t).toBeGreaterThan(1);
    await page.keyboard.press("Space");
    await expect.poll(async () => (await state()).paused).toBe(true);
    const pausedAt = (await state()).t;
    await page.waitForTimeout(1_000);
    expect((await state()).t).toBe(pausedAt);
    await page.keyboard.press("Space");
    await expect.poll(async () => (await state()).t).toBeGreaterThan(pausedAt);

    await page.keyboard.press("End");
    await expect.poll(async () => (await state()).ended).toBe(true);
    await page.keyboard.press("Home");
    await expect.poll(async () => (await state()).t).toBeLessThan(1);
    await media.evaluate((v: HTMLVideoElement) => {
      v.currentTime = v.duration / 2;
    });
    await expect
      .poll(async () => Math.round((await state()).t))
      .toBeGreaterThanOrEqual(5);
    await liveShot(page, `recordings-${protocol}-middle`);

    await expectControlsOnScreen(page);
    await page.setViewportSize({ width: 1024, height: 600 });
    await liveShot(page, `recordings-${protocol}-short-window`);
    await page.setViewportSize({ width: 1440, height: 900 });
    await expect(
      a11yViolations(page, { include: '[role="dialog"]' }),
    ).resolves.toEqual([]);
  });
}
