import type { Locator, Page } from "@playwright/test";
import { expect } from "./smoke";

export function row(page: Page, connectionName: string): Locator {
  return page.getByRole("row").filter({ hasText: connectionName });
}

export function player(page: Page): Locator {
  return page.getByRole("dialog");
}

export async function openPlayer(
  page: Page,
  connectionName: string,
): Promise<void> {
  await page.goto("/recordings");
  await row(page, connectionName)
    .getByRole("button", { name: /^Play/ })
    .click();
  await expect(player(page)).toBeVisible();
}

export function speed(page: Page): Locator {
  return player(page).getByRole("group", { name: "Playback speed" });
}

// The dialog moves focus once its opening transition ends, so focus is
// asserted after it has had time to, not straight after the click.
export async function settle(page: Page): Promise<void> {
  await page.waitForTimeout(800);
}

export function playerFocusTarget(page: Page): Locator {
  return player(page).locator("[autofocus]");
}

export function download(page: Page): Locator {
  return player(page).getByRole("button", { name: /Download/ });
}

export async function elapsedSeconds(page: Page): Promise<number> {
  const text =
    (await player(page).locator(".ap-time-elapsed").textContent()) ?? "0:00";
  const [m, s] = text.trim().split(":").map(Number);
  return m * 60 + s;
}

// The slot's store keeps recordings from earlier runs, so the empty state is
// served rather than assumed.
export async function serveEmptyList(page: Page): Promise<void> {
  await page.route("**/api/recordings?**", (route) =>
    route.fulfill({ status: 200, json: [] }),
  );
}

// In each window size the player's own controls and the speed and download
// bar stay on screen without scrolling the dialog.
export async function expectControlsOnScreen(page: Page): Promise<void> {
  for (const [width, height] of [
    [1024, 600],
    [390, 844],
    [1920, 1080],
  ]) {
    await page.setViewportSize({ width, height });
    await expect
      .poll(
        () =>
          player(page).evaluate((d) => {
            const media = d.querySelector(".ap-control-bar, video");
            const bar = d.querySelector("a[download]");
            const content = d.querySelector<HTMLElement>(
              "[data-pc-section='content']",
            );
            const bottom = (e: Element | null) =>
              e ? e.getBoundingClientRect().bottom : Infinity;
            return (
              bottom(media) <= innerHeight &&
              bottom(bar) <= innerHeight &&
              !!content &&
              content.scrollHeight <= content.clientHeight + 1
            );
          }),
        { message: `controls on screen at ${width}x${height}` },
      )
      .toBe(true);
  }
  await page.setViewportSize({ width: 1440, height: 900 });
}

export function announced(page: Page): Locator {
  return player(page).getByRole("status");
}
