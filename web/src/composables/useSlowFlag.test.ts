import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { effectScope, nextTick, ref } from "vue";
import { useSlowFlag } from "./useSlowFlag";

beforeEach(() => vi.useFakeTimers());
afterEach(() => vi.useRealTimers());

describe("useSlowFlag", () => {
  it("turns on only after the wait has lasted, and off when it ends", async () => {
    const busy = ref(true);
    const scope = effectScope();
    const slow = scope.run(() => useSlowFlag(busy, 2000))!;
    vi.advanceTimersByTime(1999);
    expect(slow.value).toBe(false);
    vi.advanceTimersByTime(1);
    expect(slow.value).toBe(true);
    busy.value = false;
    await nextTick();
    expect(slow.value).toBe(false);
    busy.value = true;
    await nextTick();
    vi.advanceTimersByTime(1000);
    expect(slow.value).toBe(false);
    scope.stop();
    vi.advanceTimersByTime(5000);
    expect(slow.value).toBe(false);
  });
});
