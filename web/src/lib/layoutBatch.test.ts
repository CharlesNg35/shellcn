import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  cancelLayout,
  flushLayout,
  requestLayout,
  type LayoutJob,
} from "./layoutBatch";

describe("layout batch", () => {
  let frames: Array<() => void>;
  beforeEach(() => {
    frames = [];
    vi.stubGlobal("requestAnimationFrame", (cb: () => void) => {
      frames.push(cb);
      return frames.length;
    });
    vi.stubGlobal("cancelAnimationFrame", () => {});
  });
  afterEach(() => vi.unstubAllGlobals());

  function fittable(
    log: string[],
    name: string,
    size = { cols: 80, rows: 24 },
  ): LayoutJob<{ cols: number; rows: number }> {
    return {
      measure: () => {
        log.push(`measure ${name}`);
        return size;
      },
      apply: () => log.push(`apply ${name}`),
    };
  }

  it("measures every job before applying any, in one frame", () => {
    const log: string[] = [];
    const a = fittable(log, "a");
    const b = fittable(log, "b");
    requestLayout(a);
    requestLayout(b);
    requestLayout(a);
    expect(frames).toHaveLength(1);
    frames[0]();
    expect(log).toEqual(["measure a", "measure b", "apply a", "apply b"]);
  });

  it("skips a job that cannot be measured and forgets cancelled ones", () => {
    const log: string[] = [];
    const hidden: LayoutJob<number> = {
      measure: () => null,
      apply: () => log.push("apply hidden"),
    };
    const gone = fittable(log, "gone");
    requestLayout(hidden);
    requestLayout(gone);
    cancelLayout(gone);
    flushLayout();
    expect(log).toEqual([]);
  });

  it("leaves the jobs past a frame's budget for the next frame, in order", () => {
    let now = 0;
    const clock = vi.spyOn(performance, "now").mockImplementation(() => now);
    const applied: string[] = [];
    const slow = (name: string): LayoutJob<number> => ({
      measure: () => 1,
      apply: () => {
        applied.push(name);
        now += 5;
      },
    });
    for (const name of ["a", "b", "c", "d"]) requestLayout(slow(name));
    frames.shift()!();
    expect(applied).toEqual(["a", "b"]);
    expect(frames).toHaveLength(1);
    frames.shift()!();
    expect(applied).toEqual(["a", "b", "c", "d"]);
    expect(frames).toHaveLength(0);
    clock.mockRestore();
  });
});
