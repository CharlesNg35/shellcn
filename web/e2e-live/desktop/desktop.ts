import { mkdirSync } from "node:fs";
import { resolve } from "node:path";
import type { Locator, Page } from "@playwright/test";
import { docker, targetContainer } from "../docker";
import { live } from "../env";
import { expect, main } from "../smoke";
import { screenshotQuietly } from "../snap";

const screens = resolve(live.root, "tmp/screens/remote-desktop");
mkdirSync(screens, { recursive: true });

export async function shot(page: Page, name: string): Promise<void> {
  await screenshotQuietly(page, { path: resolve(screens, `${name}.png`) });
}

export function screenPath(name: string): string {
  return resolve(screens, name);
}

export function viewport(page: Page): Locator {
  return main(page).getByRole("application", {
    name: "Remote desktop viewport",
  });
}

export function toolbar(page: Page): Locator {
  return main(page).getByRole("toolbar", { name: "Remote desktop controls" });
}

export function canvas(page: Page): Locator {
  return viewport(page).locator("canvas").first();
}

// Clicks a point given in remote-desktop pixels (the target is 1280x800).
export async function clickRemote(
  page: Page,
  x: number,
  y: number,
  button: "left" | "middle" | "right" = "left",
  clickCount = 1,
): Promise<void> {
  const box = await canvas(page).boundingBox();
  if (!box) throw new Error("desktop canvas has no box");
  await page.mouse.click(
    box.x + (box.width * x) / 1280,
    box.y + (box.height * y) / 800,
    {
      button,
      clickCount,
    },
  );
}

// Cheap fingerprint of the region around the target's xterm.
export function canvasHash(page: Page): Promise<number> {
  return canvas(page).evaluate((el: HTMLCanvasElement) => {
    const ctx = el.getContext("2d");
    if (!ctx) return 0;
    const { data } = ctx.getImageData(
      0,
      0,
      Math.min(el.width, 760),
      Math.min(el.height, 500),
    );
    let h = 0;
    for (let i = 0; i < data.length; i += 4 * 7)
      h = (h * 31 + data[i] + data[i + 1] * 3) | 0;
    return h;
  });
}

export function onTarget(service: string, script: string): string {
  return docker("exec", targetContainer(service), "sh", "-c", script);
}

export async function expectTargetFile(
  service: string,
  path: string,
  content: string | RegExp,
): Promise<void> {
  await expect
    .poll(() => onTarget(service, `cat ${path} 2>/dev/null || true`), {
      timeout: 15_000,
      message: `${path} on ${service}`,
    })
    .toMatch(content instanceof RegExp ? content : new RegExp(content));
}

export async function expectTargetExists(
  service: string,
  path: string,
): Promise<void> {
  await expect
    .poll(() => onTarget(service, `test -e ${path} && echo yes || echo no`), {
      timeout: 15_000,
      message: `${path} on ${service}`,
    })
    .toBe("yes");
}

export async function openClipboard(page: Page): Promise<Locator> {
  await toolbar(page)
    .getByRole("button", { name: "Clipboard and paste" })
    .click();
  const panel = page.getByRole("dialog").filter({ hasText: "Send text" });
  await expect(panel).toBeVisible();
  return panel;
}

export async function openDisplay(page: Page): Promise<Locator> {
  await toolbar(page).getByRole("button", { name: "Display settings" }).click();
  const panel = page.getByRole("dialog").filter({ hasText: "Scaling" });
  await expect(panel).toBeVisible();
  return panel;
}

export function targetUp(service: string, port: number): string {
  try {
    return onTarget(service, `nc -z 127.0.0.1 ${port} && echo up || echo down`);
  } catch {
    return "down";
  }
}

// Starts a target from a clean X session; desktop servers keep keyboard state
// injected by earlier sessions.
export async function restartTarget(
  service: string,
  port: number,
): Promise<void> {
  docker("restart", "-t", "1", targetContainer(service));
  await expect
    .poll(() => targetUp(service, port), { timeout: 30_000 })
    .toBe("up");
}

export async function typeThroughToolbar(
  page: Page,
  text: string,
): Promise<void> {
  const panel = await openClipboard(page);
  await panel.getByRole("textbox", { name: "Send text" }).fill(text);
  await panel.getByRole("button", { name: "Type it" }).click();
  await page.keyboard.press("Escape");
  await expect(panel).toBeHidden();
}
