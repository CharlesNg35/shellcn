import { describe, expect, it } from "vitest";
import { connectedComponents, layoutGraph, placeNear } from "./layout";
import type { Point, Size } from "./types";

const box: Size = { width: 100, height: 40 };

function nodes(ids: string[]) {
  return ids.map((id) => ({ id, size: box }));
}

function bounds(positions: Map<string, Point>) {
  let maxX = 0;
  let maxY = 0;
  for (const p of positions.values()) {
    maxX = Math.max(maxX, p.x + box.width);
    maxY = Math.max(maxY, p.y + box.height);
  }
  return { width: maxX, height: maxY };
}

function overlaps(positions: Map<string, Point>): boolean {
  const list = [...positions.values()];
  for (let i = 0; i < list.length; i++) {
    for (let j = i + 1; j < list.length; j++) {
      const a = list[i];
      const b = list[j];
      if (
        a.x < b.x + box.width &&
        b.x < a.x + box.width &&
        a.y < b.y + box.height &&
        b.y < a.y + box.height
      ) {
        return true;
      }
    }
  }
  return false;
}

describe("layoutGraph", () => {
  it("places every node at a finite, non-overlapping position", () => {
    const ids = Array.from({ length: 40 }, (_, i) => `n${i}`);
    const edges = ids.slice(1, 20).map((id, i) => ({
      source: id,
      target: ids[Math.floor(i / 2)],
    }));
    for (const mode of ["grid", "lr", "tb", "manual"] as const) {
      const out = layoutGraph(nodes(ids), edges, mode);
      expect(out.size).toBe(ids.length);
      for (const p of out.values()) {
        expect(Number.isFinite(p.x) && Number.isFinite(p.y)).toBe(true);
      }
      expect(overlaps(out)).toBe(false);
    }
  });

  it("packs unlinked nodes into a grid instead of one tall column", () => {
    const ids = Array.from({ length: 100 }, (_, i) => `t${i}`);
    const { width, height } = bounds(layoutGraph(nodes(ids), [], "grid"));
    expect(width / height).toBeGreaterThan(0.8);
    expect(width / height).toBeLessThan(4);
  });

  it("tiles a hub's single-link neighbours instead of stacking them", () => {
    const leaves = Array.from({ length: 60 }, (_, i) => `c${i}`);
    const out = layoutGraph(
      nodes(["hub", ...leaves]),
      leaves.map((id) => ({ source: id, target: "hub" })),
      "grid",
    );
    const { width, height } = bounds(out);
    expect(height).toBeLessThan(60 * box.height);
    expect(width / height).toBeGreaterThan(0.5);
    expect(overlaps(out)).toBe(false);
    for (const id of leaves)
      expect(out.get(id)!.x + box.width).toBeLessThan(out.get("hub")!.x);
  });

  it("lays out left-to-right and top-to-bottom chains along their axis", () => {
    const ids = ["a", "b", "c"];
    const edges = [
      { source: "a", target: "b" },
      { source: "b", target: "c" },
    ];
    const lr = layoutGraph(nodes(ids), edges, "lr");
    expect(lr.get("a")!.x).toBeLessThan(lr.get("b")!.x);
    expect(lr.get("b")!.x).toBeLessThan(lr.get("c")!.x);
    const tb = layoutGraph(nodes(ids), edges, "tb");
    expect(tb.get("a")!.y).toBeLessThan(tb.get("b")!.y);
    expect(tb.get("b")!.y).toBeLessThan(tb.get("c")!.y);
  });

  it("ignores self links, duplicates and edges to unknown nodes", () => {
    const out = layoutGraph(
      [...nodes(["a", "b"]), { id: "a", size: box }],
      [
        { source: "a", target: "a" },
        { source: "a", target: "ghost" },
        { source: "a", target: "b" },
        { source: "a", target: "b" },
      ],
      "grid",
    );
    expect([...out.keys()].sort()).toEqual(["a", "b"]);
  });

  it("handles an empty graph", () => {
    expect(layoutGraph([], [], "grid").size).toBe(0);
    expect(layoutGraph([], [], "lr").size).toBe(0);
  });

  it("lays out 500 nodes quickly", () => {
    const ids = Array.from({ length: 500 }, (_, i) => `n${i}`);
    const edges = [];
    for (let k = 0; k < 40; k++) {
      for (let j = 1; j < 10; j++) {
        edges.push({
          source: `n${k * 10 + j}`,
          target: `n${k * 10 + Math.floor(j / 2)}`,
        });
      }
    }
    const started = performance.now();
    const out = layoutGraph(nodes(ids), edges, "grid");
    expect(out.size).toBe(500);
    expect(performance.now() - started).toBeLessThan(1500);
  });
});

describe("connectedComponents", () => {
  it("groups nodes reachable from one another", () => {
    const adj = new Map([
      ["a", new Set(["b"])],
      ["b", new Set(["a"])],
      ["c", new Set<string>()],
    ]);
    expect(connectedComponents(["a", "b", "c"], adj)).toEqual([
      ["a", "b"],
      ["c"],
    ]);
  });
});

describe("placeNear", () => {
  it("puts new nodes to the right of the anchor", () => {
    const sizes = new Map([
      ["x", box],
      ["y", box],
    ]);
    const out = placeNear(
      { x: 10, y: 20, width: 100, height: 40 },
      ["x", "y"],
      sizes,
    );
    for (const p of out.values()) expect(p.x).toBeGreaterThan(110);
  });
});
