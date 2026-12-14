import type { Locator, Page } from "@playwright/test";
import { liveShot } from "./screens";
import { expect, main } from "./smoke";

export const WIDTHS = [1024, 768];

export const TITLE_MIN_PX = 150;

export function detailHeader(page: Page): Locator {
  return main(page).locator("header").last();
}

// The title keeps a readable width (or its whole text, when shorter), nothing
// spills out of the header, and every action stays reachable: inline or in the
// More menu.

export async function expectHeaderFits(
  page: Page,
  actions: string[],
): Promise<void> {
  const header = detailHeader(page);
  const title = header.getByRole("heading", { level: 2 });
  await expect(async () => {
    const m = await title.evaluate((el) => ({
      width: el.clientWidth,
      full: el.scrollWidth,
      tip: el.getAttribute("title"),
      text: el.textContent?.trim(),
    }));
    expect(m.width).toBeGreaterThanOrEqual(Math.min(m.full, TITLE_MIN_PX));
    expect(m.tip).toBe(m.text);
    const spill = await header.evaluate(
      (el) => el.scrollWidth - el.clientWidth,
    );
    expect(spill).toBeLessThanOrEqual(0);
    const squeezed = await header
      .getByRole("button")
      .evaluateAll((els) =>
        els
          .filter((el) =>
            [el, ...el.querySelectorAll("span")].some(
              (part) => part.scrollWidth > part.clientWidth + 1,
            ),
          )
          .map((el) => el.getAttribute("aria-label")),
      );
    expect(squeezed).toEqual([]);
  }).toPass({ timeout: 5_000 });

  const more = header.getByRole("button", { name: "More actions" });
  const hidden: string[] = [];
  for (const name of actions) {
    const inline = header.getByRole("button", { name, exact: true });
    if (!(await inline.isVisible())) hidden.push(name);
  }
  if (!hidden.length) return;
  await more.click();
  const menu = page.getByRole("menu").last();
  for (const name of hidden) {
    await expect(menu.getByRole("menuitem", { name })).toBeVisible();
  }
  await page.keyboard.press("Escape");
  await expect(menu).toBeHidden();
}

export async function atEachWidth(
  page: Page,
  name: string,
  actions: string[],
): Promise<void> {
  for (const width of WIDTHS) {
    await page.setViewportSize({ width, height: 800 });
    await expectHeaderFits(page, actions);
    await liveShot(page, `${name}-${width}`);
  }
  await page.setViewportSize({ width: 1440, height: 900 });
  await expect.poll(() => inlineActions(detailHeader(page))).toEqual(actions);
}

// Labels of the header actions shown inline; menus and the More button
// carry aria-haspopup.
export function inlineActions(header: Locator): Promise<string[]> {
  return header.getByRole("button").evaluateAll((els) =>
    els
      .filter((el) => !el.hasAttribute("aria-haspopup"))
      .map((el) => el.getAttribute("aria-label") ?? "")
      .filter(Boolean),
  );
}
