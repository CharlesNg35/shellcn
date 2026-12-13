import { describe, it, expect, vi, afterEach } from "vitest";
import { effectScope, nextTick, ref } from "vue";
import { useVirtualRows } from "./useVirtualRows";

afterEach(() => vi.useRealTimers());

function rows(count: number) {
  const n = ref(0);
  const scope = effectScope();
  const r = scope.run(() =>
    useVirtualRows({
      scroller: () => null,
      count: n,
      rowHeight: ref(25),
      enabled: ref(false),
    }),
  )!;
  return { n, r, scope, fill: () => (n.value = count) };
}

describe("useVirtualRows first paint", () => {
  it("mounts a screenful first and the rest a frame later", async () => {
    vi.useFakeTimers();
    const { n, r, scope, fill } = rows(50);
    fill();
    expect(r.visible.value).toHaveLength(25);
    await vi.advanceTimersByTimeAsync(50);
    expect(r.visible.value).toHaveLength(50);
    // A refresh with rows already shown patches them all at once.
    n.value = 49;
    await nextTick();
    expect(r.visible.value).toHaveLength(49);
    scope.stop();
  });

  it("shows a short page whole at once", () => {
    const { r, scope, fill } = rows(10);
    fill();
    expect(r.visible.value).toHaveLength(10);
    scope.stop();
  });
});
