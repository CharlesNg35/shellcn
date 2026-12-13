import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { effectScope, nextTick, ref } from "vue";
import { REVEAL_EDGE_PX, useToolbarReveal } from "./useToolbarReveal";

function pointerAt(y: number): PointerEvent {
  return { clientY: y } as PointerEvent;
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

    reveal.onPointerMove(pointerAt(300), 0);
    expect(reveal.shown.value).toBe(false);
    reveal.onPointerMove(pointerAt(REVEAL_EDGE_PX - 2), 0);
    expect(reveal.shown.value).toBe(true);
    reveal.onToolbarEnter();
    vi.advanceTimersByTime(5000);
    expect(reveal.shown.value).toBe(true);
    reveal.onToolbarLeave();
    vi.advanceTimersByTime(1500);
    expect(reveal.shown.value).toBe(false);
  });

  it("stays shown while focused, while a menu is open, or when pinned", async () => {
    const { fullscreen, reveal } = setup();
    fullscreen.value = true;
    await nextTick();
    vi.advanceTimersByTime(1500);
    reveal.focused.value = true;
    expect(reveal.shown.value).toBe(true);
    reveal.focused.value = false;
    reveal.engaged.value = true;
    expect(reveal.shown.value).toBe(true);
    reveal.engaged.value = false;
    reveal.pinned.value = true;
    expect(reveal.floating.value).toBe(false);
    expect(reveal.shown.value).toBe(true);
  });
});
