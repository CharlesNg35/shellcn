import type { Page } from "@playwright/test";
import { snapCurrent } from "./snap";
import { expect, main } from "./smoke";

export const WIDTHS = [1024, 1440, 1920];

export interface Fit {
  // Data columns the view's right edge cuts into a sliver.
  cutHeads: string[];
  // Badges, numbers and short text clipped inside their own cell.
  clipped: string[];
  hint: boolean;
  // Height of the table toolbar; one row is about 49 px.
  toolbarPx: number;
}

// fit reads what a user sees: which headers the viewport cuts and which
// short values (badges, numbers, enums) do not fit their cell. Long text
// clips by design: it gives its width up so the columns after it stay visible.

export async function fit(page: Page): Promise<Fit> {
  const out = await main(page)
    .locator('[data-test="grid-scroller"]')
    .last()
    .evaluate((scroller) => {
      // The view ends where the sticky row-menu column starts.
      const box = scroller.getBoundingClientRect();
      const edge = Math.min(
        box.left + scroller.clientWidth,
        ...[
          ...scroller.querySelectorAll<HTMLElement>(
            'thead th[data-sticky="right"]',
          ),
        ].map((th) => th.getBoundingClientRect().left),
      );
      const cutHeads = [
        ...scroller.querySelectorAll<HTMLElement>("thead th[data-col-head]"),
      ]
        .filter((th) => {
          const r = th.getBoundingClientRect();
          return r.left < edge && r.right > edge + 1;
        })
        .map((th) => th.dataset.colHead ?? "");
      const clipped: string[] = [];
      for (const td of scroller.querySelectorAll<HTMLElement>(
        "tbody tr:nth-child(-n+20) td[data-col]",
      )) {
        const tag = td.querySelector<HTMLElement>('[data-pc-name="tag"]');
        const text = td.querySelector<HTMLElement>("[data-cell-text]");
        const el = tag ?? text;
        if (!el) continue;
        if (td.getBoundingClientRect().right > edge) continue;
        const natural = el.scrollWidth;
        const cut =
          el.scrollWidth > el.clientWidth + 1 ||
          el.getBoundingClientRect().right >
            td.getBoundingClientRect().right + 1;
        if (cut && natural <= 140) clipped.push(td.dataset.col ?? "");
      }
      return { cutHeads, clipped: [...new Set(clipped)] };
    });
  const hint = await page.locator('[data-test="scroll-hint"]').isVisible();
  const toolbar = main(page).locator('[data-test="table-toolbar"]').last();
  const toolbarPx = (await toolbar.count())
    ? Math.round((await toolbar.boundingBox())?.height ?? 0)
    : 0;
  return { ...out, hint, toolbarPx };
}

export async function sweep(page: Page, name: string): Promise<Fit[]> {
  const fits: Fit[] = [];
  for (const width of WIDTHS) {
    await page.setViewportSize({ width, height: 900 });
    await page.waitForTimeout(250);
    const f = await fit(page);
    console.log(`[fit] ${name}@${width}: ${JSON.stringify(f)}`);
    await snapCurrent(page, `${name}-${width}`);
    expect(f.clipped, `${name}@${width} clips short values`).toEqual([]);
    // A column is fully shown or wholly past the edge behind the hint,
    // never a sliver; the toolbar stays one row.
    expect(f.cutHeads, `${name}@${width} cuts a column`).toEqual([]);
    expect(f.toolbarPx, `${name}@${width} toolbar rows`).toBeLessThan(56);
    fits.push(f);
  }
  return fits;
}
