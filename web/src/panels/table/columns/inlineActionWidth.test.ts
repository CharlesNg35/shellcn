import { afterEach, describe, expect, it, vi } from "vitest";
import { ref } from "vue";

afterEach(() => {
  vi.unstubAllGlobals();
  vi.resetModules();
});

async function load() {
  return import("./useColumnBindings");
}

describe("inline action column width", () => {
  it("fits a button to its label, icon and chrome", async () => {
    const { inlineActionPx } = await load();
    // 22 chrome + 20 icon + 4 × 7.5 for "Open" without a canvas.
    expect(inlineActionPx("Open", true)).toBe(72);
    expect(inlineActionPx("Open", false)).toBe(52);
    expect(inlineActionPx("Port forward", true)).toBeGreaterThan(
      inlineActionPx("Open", true),
    );
  });

  it("measures the label in the button's font when a canvas exists", async () => {
    const measureText = vi.fn((text: string) => ({ width: text.length * 10 }));
    const ctx = { font: "", measureText };
    vi.stubGlobal(
      "OffscreenCanvas",
      class {
        getContext() {
          return ctx;
        }
      },
    );
    const { inlineActionPx } = await load();
    expect(inlineActionPx("Open", true)).toBe(22 + 20 + 40);
    expect(measureText).toHaveBeenCalledWith("Open");
    expect(ctx.font).toMatch(/^500 12px /);
  });

  it("gives the column its buttons, their gap and its own padding, whatever the density", async () => {
    const { INLINE_CELL_PAD_PX, inlineColumnPx, useColumnBindings } =
      await load();
    expect(inlineColumnPx([])).toBe(0);
    expect(inlineColumnPx([72])).toBe(72 + 2 * INLINE_CELL_PAD_PX);
    expect(inlineColumnPx([72, 60])).toBe(72 + 4 + 60 + 2 * INLINE_CELL_PAD_PX);

    const b = useColumnBindings({
      columns: ref([{ key: "name", label: "Name" }]),
      widthVar: (key: string) => `--w-${key}`,
      pinnedKeys: ref([]),
      selectable: ref(false),
      showDelete: ref(false),
      showDetail: ref(false),
      showMenu: ref(true),
      inlineActionWidths: ref([72]),
    });
    const style = b.inlineBinding.value.style;
    expect(style.width).toBe(`${72 + 2 * INLINE_CELL_PAD_PX}px`);
    expect(style.paddingLeft).toBe(`${INLINE_CELL_PAD_PX}px`);
    expect(style.paddingRight).toBe(`${INLINE_CELL_PAD_PX}px`);
  });
});
