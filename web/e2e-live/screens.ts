import { mkdirSync } from "node:fs";
import { resolve } from "node:path";
import type { Page } from "@playwright/test";
import { live } from "./env";
import { pickTheme, screenshotQuietly } from "./snap";

// Screenshots for visual review land in LIVE_SCREENS_DIR (default
// tmp/screens/live); set LIVE_SCREENS=0 to skip them.
const dir =
  process.env.LIVE_SCREENS_DIR ?? resolve(live.root, "tmp/screens/live");
const enabled = process.env.LIVE_SCREENS !== "0";

// Uses the real header toggle so JS-themed surfaces (terminal, editor) follow;
// behind a modal mask it can't be clicked, so the class is flipped instead.
async function toggleTheme(page: Page): Promise<void> {
  if (await page.locator("[data-pc-section='mask']").count()) {
    await page.evaluate(() =>
      document.documentElement.classList.toggle("dark"),
    );
  } else {
    const dark = await page.evaluate(() =>
      document.documentElement.classList.contains("dark"),
    );
    await pickTheme(page, dark ? "light" : "dark");
  }
  await page.waitForTimeout(200);
}

// Captures the page in both themes and leaves the theme as it was. prepare
// runs before each capture, e.g. to hover again after the theme toggle moved
// the pointer.
export async function liveShot(
  page: Page,
  name: string,
  prepare?: () => Promise<void>,
): Promise<void> {
  if (!enabled) return;
  mkdirSync(dir, { recursive: true });
  const dark = await page.evaluate(() =>
    document.documentElement.classList.contains("dark"),
  );
  const first = dark ? "dark" : "light";
  const second = dark ? "light" : "dark";
  await prepare?.();
  await screenshotQuietly(page, { path: resolve(dir, `${name}-${first}.png`) });
  await toggleTheme(page);
  await prepare?.();
  await screenshotQuietly(page, {
    path: resolve(dir, `${name}-${second}.png`),
  });
  await toggleTheme(page);
}
