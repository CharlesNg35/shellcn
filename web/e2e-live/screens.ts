import { mkdirSync } from "node:fs";
import { resolve } from "node:path";
import type { Page } from "@playwright/test";
import { live } from "./env";

// Screenshots for visual review land in LIVE_SCREENS_DIR (default
// tmp/screens/live); unset LIVE_SCREENS to skip them in CI runs.
const dir =
  process.env.LIVE_SCREENS_DIR ?? resolve(live.root, "tmp/screens/live");
const enabled = process.env.LIVE_SCREENS !== "0";

// Flips the theme class directly: the header toggle is unreachable behind a
// modal mask, and the shot must not change app state.
async function toggleTheme(page: Page): Promise<void> {
  await page.evaluate(() => document.documentElement.classList.toggle("dark"));
  await page.waitForTimeout(150);
}

// Captures the page in both themes and leaves the theme as it was.
export async function liveShot(page: Page, name: string): Promise<void> {
  if (!enabled) return;
  mkdirSync(dir, { recursive: true });
  const dark = await page.evaluate(() =>
    document.documentElement.classList.contains("dark"),
  );
  const first = dark ? "dark" : "light";
  const second = dark ? "light" : "dark";
  await page.screenshot({ path: resolve(dir, `${name}-${first}.png`) });
  await toggleTheme(page);
  await page.screenshot({ path: resolve(dir, `${name}-${second}.png`) });
  await toggleTheme(page);
}
