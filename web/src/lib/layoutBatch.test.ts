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
});
