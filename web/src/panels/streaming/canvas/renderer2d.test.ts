import { afterEach, describe, expect, it, vi } from "vitest";
import { Canvas2DRenderer } from "./renderer2d";

class TrackingContext {
  matrix = [2, 0, 0, 2, 0, 0];
  stack: number[][] = [];
  seen: number[][] = [];
  save() {
    this.stack.push([...this.matrix]);
  }
  restore() {
    this.matrix = this.stack.pop() ?? this.matrix;
  }
  setTransform(...m: number[]) {
    this.matrix = m;
  }
  isPointInPath() {
    this.seen.push([...this.matrix]);
    return true;
  }
}

afterEach(() => vi.unstubAllGlobals());

describe("Canvas2DRenderer path hit testing", () => {
  it("tests path regions without the HiDPI transform and restores it", () => {
    vi.stubGlobal(
      "Path2D",
      class {
        constructor(public d: string) {}
      },
    );
    const ctx = new TrackingContext();
    const canvas = {
      getContext: () => ctx,
    } as unknown as HTMLCanvasElement;
    const renderer = new Canvas2DRenderer(() => {});
    renderer.attach(canvas);
    const hit = (
      renderer as unknown as {
        isPointInPath(d: string, p: { x: number; y: number }): boolean;
      }
    ).isPointInPath("M0 0 L10 0 L10 10 Z", { x: 5, y: 5 });
    expect(hit).toBe(true);
    expect(ctx.seen).toEqual([[1, 0, 0, 1, 0, 0]]);
    expect(ctx.matrix).toEqual([2, 0, 0, 2, 0, 0]);
  });
});
