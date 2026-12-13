import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  COLUMN_RESIZE_DELAY_MS,
  createResizeDebouncer,
  REFLOW_LINE_THRESHOLD,
  type Resizable,
} from "./resizeDebouncer";

function terminal(
  lines: number,
): Resizable & { calls: Array<[number, number]> } {
  const t = {
    cols: 80,
    rows: 24,
    buffer: { normal: { length: lines } },
    calls: [] as Array<[number, number]>,
    resize(cols: number, rows: number) {
      t.calls.push([cols, rows]);
      t.cols = cols;
      t.rows = rows;
    },
  };
  return t;
}

describe("terminal resize debouncer", () => {
  beforeEach(() =>
    vi.useFakeTimers({
      toFake: [
        "setTimeout",
        "clearTimeout",
        "requestAnimationFrame",
        "cancelAnimationFrame",
      ],
    }),
  );
  afterEach(() => {
    vi.runOnlyPendingTimers();
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  it("resizes a short buffer at once", () => {
    const t = terminal(REFLOW_LINE_THRESHOLD - 1);
    createResizeDebouncer(() => t).resize(100, 30);
    expect(t.calls).toEqual([[100, 30]]);
  });

  it("follows rows at once but waits for a pause before reflowing columns", () => {
    const t = terminal(5000);
    const resizer = createResizeDebouncer(() => t);
    resizer.resize(90, 30);
    resizer.resize(95, 31);
    resizer.resize(100, 32);
    expect(t.calls).toEqual([
      [80, 30],
      [80, 31],
      [80, 32],
    ]);
    vi.advanceTimersByTime(COLUMN_RESIZE_DELAY_MS + 16);
    expect(t.calls.at(-1)).toEqual([100, 32]);
    expect(t.calls).toHaveLength(4);
  });

  it("drops a pending width once the width returns to the current one", () => {
    const t = terminal(5000);
    const resizer = createResizeDebouncer(() => t);
    resizer.resize(100, 24);
    resizer.resize(80, 24);
    vi.advanceTimersByTime(COLUMN_RESIZE_DELAY_MS);
    expect(t.calls).toEqual([]);
  });

  it("applies an explicit fit immediately and cancels a pending one", () => {
    const t = terminal(5000);
    const resizer = createResizeDebouncer(() => t);
    resizer.resize(100, 24);
    resizer.now(120, 40);
    vi.advanceTimersByTime(COLUMN_RESIZE_DELAY_MS);
    expect(t.calls).toEqual([[120, 40]]);
  });

  it("does nothing once the terminal is gone", () => {
    const t = terminal(5000);
    let current: Resizable | null = t;
    const resizer = createResizeDebouncer(() => current);
    resizer.resize(100, 24);
    current = null;
    vi.advanceTimersByTime(COLUMN_RESIZE_DELAY_MS);
    expect(t.calls).toEqual([]);
  });

  it("spreads the reflows of many terminals over frames within a budget", () => {
    let clock = 0;
    vi.spyOn(performance, "now").mockImplementation(() => clock);
    const terms = Array.from({ length: 4 }, () => {
      const t = terminal(5000);
      const resize = t.resize.bind(t);
      t.resize = (cols, rows) => {
        resize(cols, rows);
        clock += 5;
      };
      return t;
    });
    for (const t of terms) createResizeDebouncer(() => t).resize(120, 24);
    vi.advanceTimersByTime(COLUMN_RESIZE_DELAY_MS);
    const done = () => terms.filter((t) => t.cols === 120).length;
    vi.advanceTimersByTime(16);
    expect(done()).toBe(2);
    vi.advanceTimersByTime(32);
    expect(done()).toBe(4);
  });
});
