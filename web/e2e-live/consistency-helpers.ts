import type { Locator, Page } from "@playwright/test";
import { liveShot } from "./screens";
import { expect, grid, main } from "./smoke";

export const WIDTHS = [1280, 1920];

export async function shots(page: Page, name: string): Promise<void> {
  for (const width of WIDTHS) {
    await page.setViewportSize({ width, height: 900 });
    await liveShot(page, `${name}-${width}`);
  }
  await page.setViewportSize({ width: 1280, height: 900 });
}

export function detailHeader(page: Page): Locator {
  return main(page).locator("header").last();
}

// A solid button carries no border class; outlined and text buttons do.

export async function solidButtons(scope: Locator): Promise<string[]> {
  return scope
    .getByRole("button")
    .evaluateAll((els) =>
      els
        .filter((el) => !/\bborder\b/.test(el.className))
        .map((el) => el.getAttribute("aria-label") ?? el.textContent ?? ""),
    );
}

// The connection title and the header bar never overlap: the title ellipsizes
// and the bar's actions fold to icons that keep their accessible names.

export async function expectHeaderClear(page: Page): Promise<void> {
  const title = main(page).locator('[data-test="connection-title"]');
  const bar = main(page).locator('[data-test="connection-header-bar"]');
  await expect(async () => {
    const t = await title.boundingBox();
    const b = await bar.boundingBox();
    expect(t && b).toBeTruthy();
    expect(t!.x + t!.width).toBeLessThanOrEqual(b!.x + 0.5);
  }).toPass({ timeout: 5_000 });
  const h1 = title.locator("h1");
  const clipped = await h1.evaluate((el) => {
    const s = getComputedStyle(el);
    return {
      overflows: el.scrollWidth > el.clientWidth,
      ellipsis: s.textOverflow === "ellipsis" && s.overflowX === "hidden",
      width: el.clientWidth,
    };
  });
  if (clipped.overflows) expect(clipped.ellipsis).toBe(true);
  expect(clipped.width).toBeGreaterThan(80);
  for (const name of ["Cluster Shell", "Apply YAML"]) {
    await expect(bar.getByRole("button", { name })).toBeVisible();
  }
}

export async function openRow(page: Page, text: string): Promise<void> {
  await grid(page)
    .getByRole("row")
    .filter({ hasText: text })
    .first()
    .getByRole("gridcell")
    .nth(1)
    .click();
}
