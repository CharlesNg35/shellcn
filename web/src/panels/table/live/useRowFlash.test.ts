import { afterEach, describe, expect, it, vi } from "vitest";
import { effectScope } from "vue";
import type { Row } from "@/types/projection";
import { useRowFlash } from "./useRowFlash";

const id = (row: Row) => (row.id as string | undefined) ?? null;

function setup() {
  const scope = effectScope();
  const flash = scope.run(() => useRowFlash(id))!;
  return { flash, scope };
}

describe("useRowFlash", () => {
  afterEach(() => vi.useRealTimers());

  it("flashes added and changed rows, then clears", () => {
    vi.useFakeTimers();
    const { flash, scope } = setup();
    const a = { id: "a", v: 1 };
    const b = { id: "b", v: 1 };
    const c = { id: "c", v: 1 };
    flash.compare([a, b, c], [a, { id: "b", v: 2 }, c, { id: "d", v: 1 }]);
    expect(flash.isFlashing(a)).toBe(false);
    expect(flash.isFlashing({ id: "b" })).toBe(true);
    expect(flash.isFlashing({ id: "d" })).toBe(true);
    vi.advanceTimersByTime(2000);
    expect(flash.isFlashing({ id: "b" })).toBe(false);
    scope.stop();
  });

  it("ignores a refresh that replaces every row or has no identity", () => {
    const { flash, scope } = setup();
    flash.compare([{ id: "a", v: 1 }], [{ id: "a", v: 2 }]);
    expect(flash.isFlashing({ id: "a" })).toBe(false);
    flash.compare([{ v: 1 }, { id: "x" }], [{ v: 2 }, { id: "x" }]);
    expect(flash.isFlashing({ v: 2 })).toBe(false);
    flash.compare([], [{ id: "a" }]);
    expect(flash.isFlashing({ id: "a" })).toBe(false);
    scope.stop();
  });
});
