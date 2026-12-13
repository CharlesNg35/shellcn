import type { Locator } from "@playwright/test";

// WCAG contrast between an element's border and the background behind it.
export async function borderContrast(el: Locator): Promise<number> {
  return el.evaluate((node) => {
    const rgb = (c: string) =>
      (c.match(/[\d.]+/g) ?? []).slice(0, 3).map(Number);
    const lum = ([r, g, b]: number[]) => {
      const f = (v: number) => {
        const s = v / 255;
        return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
      };
      return 0.2126 * f(r) + 0.7152 * f(g) + 0.0722 * f(b);
    };
    let bg = "rgb(255, 255, 255)";
    for (let el = node.parentElement; el; el = el.parentElement) {
      const c = getComputedStyle(el).backgroundColor;
      if (c && !c.startsWith("rgba(0, 0, 0, 0") && c !== "transparent") {
        bg = c;
        break;
      }
    }
    const a = lum(rgb(getComputedStyle(node).borderTopColor));
    const b = lum(rgb(bg));
    return (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05);
  });
}
