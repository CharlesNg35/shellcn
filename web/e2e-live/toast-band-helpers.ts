import { mkdirSync } from "node:fs";
import { resolve } from "node:path";
import type { Locator, Page } from "@playwright/test";
import { live } from "./env";
import { expect } from "./smoke";

export async function zoom200(page: Page): Promise<void> {
  await page.setViewportSize({ width: 720, height: 450 });
}

export const shots =
  process.env.LIVE_SCREENS_DIR ?? resolve(live.root, "tmp/screens/live");

export async function shot(page: Page, name: string): Promise<void> {
  if (process.env.LIVE_SCREENS === "0") return;
  mkdirSync(shots, { recursive: true });
  await page.screenshot({ path: resolve(shots, `toast-band-${name}.png`) });
}

// A hovered toast pauses; it must still end above the docked bar's top edge.

export async function expectToastClearsDock(toast: Locator, dock: Locator) {
  await toast.hover();
  await expect
    .poll(async () => {
      const t = await toast.boundingBox();
      const d = await dock.boundingBox();
      return t && d ? Math.floor(d.y - (t.y + t.height)) : -1;
    })
    .toBeGreaterThanOrEqual(0);
}

export async function toasterClearance(page: Page) {
  return page.evaluate(() => {
    const toaster = document.querySelector<HTMLElement>(".shell-toaster")!;
    const dock = [
      ...document.querySelectorAll<HTMLElement>("main [data-bottom-dock]"),
    ]
      .filter((e) => e.getBoundingClientRect().height)
      .pop()!;
    return {
      toaster: parseFloat(getComputedStyle(toaster).bottom),
      dockTop: Math.round(
        window.innerHeight - dock.getBoundingClientRect().top,
      ),
    };
  });
}
