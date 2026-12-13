import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { effectScope, nextTick, ref } from "vue";
import { REVEAL_EDGE_PX, useToolbarReveal } from "./useToolbarReveal";

const BAR = 36;

function pointerAt(y: number): PointerEvent {
  return { clientY: y } as PointerEvent;
}

function focusOn(visible: boolean): FocusEvent {
  const target = { matches: (q: string) => q === ":focus-visible" && visible };
  return { target } as unknown as FocusEvent;
}

describe("desktop toolbar reveal", () => {
  beforeEach(() => {
    localStorage.clear();
    vi.useFakeTimers();
  });
  afterEach(() => vi.useRealTimers());

  function setup() {
    const fullscreen = ref(false);
    const scope = effectScope();
    const reveal = scope.run(() =>
      useToolbarReveal(fullscreen, "test.pinned"),
    )!;
    return { fullscreen, reveal, scope };
  }

  it("stays docked outside full screen", () => {
    const { reveal } = setup();
    expect(reveal.floating.value).toBe(false);
    expect(reveal.shown.value).toBe(true);
  });

  it("peeks on entering full screen, then hides until the top edge is pointed at", async () => {
    const { fullscreen, reveal } = setup();
    fullscreen.value = true;
    await nextTick();
    expect(reveal.shown.value).toBe(true);
    vi.advanceTimersByTime(1500);
    expect(reveal.shown.value).toBe(false);

    reveal.onPointerMove(pointerAt(300), 0, BAR);
    expect(reveal.shown.value).toBe(false);
    reveal.onPointerMove(pointerAt(REVEAL_EDGE_PX - 2), 0, BAR);
    expect(reveal.shown.value).toBe(true);
    reveal.onPointerMove(pointerAt(BAR - 4), 0, BAR);
    vi.advanceTimersByTime(5000);
    expect(reveal.shown.value).toBe(true);
    reveal.onPointerMove(pointerAt(400), 0, BAR);
    vi.advanceTimersByTime(1500);
    expect(reveal.shown.value).toBe(false);
  });

  it("hides once the pointer leaves a bar that appeared under it", async () => {
    const { fullscreen, reveal } = setup();
    fullscreen.value = true;
    await nextTick();
    reveal.onPointerMove(pointerAt(20), 0, BAR);
    vi.advanceTimersByTime(5000);
    expect(reveal.shown.value).toBe(true);
    reveal.onPointerMove(pointerAt(500), 0, BAR);
    vi.advanceTimersByTime(1500);
    expect(reveal.shown.value).toBe(false);
  });

  it("stays shown while focused, while a menu is open, or when pinned", async () => {
    const { fullscreen, reveal } = setup();
    fullscreen.value = true;
    await nextTick();
    vi.advanceTimersByTime(1500);
    reveal.onFocusIn(focusOn(true));
    expect(reveal.shown.value).toBe(true);
    reveal.onFocusOut();
    reveal.engaged.value = true;
    expect(reveal.shown.value).toBe(true);
    reveal.engaged.value = false;
    reveal.pinned.value = true;
    expect(reveal.floating.value).toBe(false);
    expect(reveal.shown.value).toBe(true);
  });

  it("hides even though a click left focus on a toolbar button", async () => {
    const { fullscreen, reveal } = setup();
    fullscreen.value = true;
    await nextTick();
    reveal.onFocusIn(focusOn(false));
    vi.advanceTimersByTime(1500);
    expect(reveal.shown.value).toBe(false);
  });
});
