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
        d: string;
        constructor(d: string) {
          this.d = d;
        }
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

  it("keeps a bounded image cache and releases everything on dispose", () => {
    vi.stubGlobal(
      "Image",
      class {
        onload: (() => void) | null = null;
        onerror: (() => void) | null = null;
        crossOrigin = "";
        src = "";
      },
    );
    const renderer = new Canvas2DRenderer(() => {});
    const internals = renderer as unknown as {
      loadImage(src: string, onload: () => void): unknown;
      imageCache: Map<string, unknown>;
    };
    for (let i = 0; i < 1000; i++)
      internals.loadImage(`data:image/png;base64,${i}`, () => {});
    expect(internals.imageCache.size).toBeLessThanOrEqual(128);
    renderer.dispose();
    expect(internals.imageCache.size).toBe(0);
  });
});
