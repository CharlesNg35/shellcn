import { onScopeDispose, ref, shallowRef, type Ref } from "vue";
import { placeNear } from "./layout";
import { createLayoutRunner, type LayoutResult } from "./layoutRunner";
import { nodeSize, type GraphSlice } from "./model";
import type { GraphLayoutMode, Point, Size } from "./types";

function readStored(key: string): Map<string, Point> {
  try {
    const raw = localStorage.getItem(key);
    if (!raw) return new Map();
    const parsed = JSON.parse(raw) as Record<string, [number, number]>;
    const out = new Map<string, Point>();
    for (const [id, pair] of Object.entries(parsed)) {
      if (Array.isArray(pair) && pair.every(Number.isFinite)) {
        out.set(id, { x: pair[0], y: pair[1] });
      }
    }
    return out;
  } catch {
    return new Map();
  }
}

function writeStored(key: string, positions: Map<string, Point>): void {
  try {
    if (!positions.size) {
      localStorage.removeItem(key);
      return;
    }
    const doc: Record<string, [number, number]> = {};
    for (const [id, p] of positions)
      doc[id] = [Math.round(p.x), Math.round(p.y)];
    localStorage.setItem(key, JSON.stringify(doc));
  } catch {
    // Storage full or disabled: positions still hold for this session.
  }
}

export function useGraphLayout(
  slice: Ref<GraphSlice>,
  initialMode: GraphLayoutMode,
  storageKey: () => string,
  aspect: () => number,
) {
  const mode = ref<GraphLayoutMode>(initialMode);
  const positions = shallowRef(new Map<string, Point>());
  // Follows the mode only once its positions land, so switching modes does not
  // rebuild every node twice (old positions, then new ones).
  const vertical = ref(initialMode === "tb");
  let dragged = new Map<string, Point>();

  const runner = createLayoutRunner();
  const computing = ref(false);
  let jobs = 0;
  onScopeDispose(runner.dispose);

  function keepDragged(next: LayoutResult): LayoutResult {
    for (const [id, p] of dragged) if (next.has(id)) next.set(id, { ...p });
    return next;
  }

  // Positions for a slice the caller commits in the same tick as the positions,
  // so nodes never render without a place.
  function prepare(
    target: GraphSlice,
  ): LayoutResult | Promise<LayoutResult | null> {
    const job = ++jobs;
    const result = runner.run({
      nodes: target.nodes.map((n) => ({ id: n.id, size: nodeSize(n) })),
      edges: target.edges.map((e) => ({ source: e.source, target: e.target })),
      mode: mode.value,
      aspect: aspect(),
    });
    if (result instanceof Map) {
      computing.value = false;
      return keepDragged(result);
    }
    computing.value = true;
    return result.then((laid) => {
      if (job === jobs) computing.value = false;
      return laid && keepDragged(laid);
    });
  }

  function apply(next: LayoutResult): void {
    positions.value = next;
    vertical.value = mode.value === "tb";
  }

  function compute(): boolean | Promise<boolean> {
    const result = prepare(slice.value);
    if (result instanceof Map) {
      apply(result);
      return true;
    }
    return result.then((laid) => {
      if (!laid) return false;
      apply(laid);
      return true;
    });
  }

  function restore(): void {
    dragged = mode.value === "manual" ? readStored(storageKey()) : new Map();
  }

  function setMode(next: GraphLayoutMode): boolean | Promise<boolean> {
    if (next === mode.value) return false;
    mode.value = next;
    dragged = next === "manual" ? readStored(storageKey()) : new Map();
    return compute();
  }

  function relayout(): boolean | Promise<boolean> {
    dragged = new Map();
    if (mode.value === "manual") writeStored(storageKey(), dragged);
    return compute();
  }

  function placeAdded(anchorId: string, ids: string[]): void {
    if (!ids.length) return;
    runner.cancel();
    computing.value = false;
    const sizes = new Map<string, Size>();
    for (const n of slice.value.nodes) sizes.set(n.id, nodeSize(n));
    const anchor = positions.value.get(anchorId) ?? { x: 0, y: 0 };
    const anchorSize = sizes.get(anchorId) ?? { width: 0, height: 0 };
    const placed = placeNear({ ...anchor, ...anchorSize }, ids, sizes);
    const next = new Map(positions.value);
    for (const [id, p] of placed) next.set(id, p);
    positions.value = next;
  }

  // Vue Flow already moved the node; the map is updated in place so the next
  // rebuild keeps the spot without re-rendering every node now.
  function recordDrag(moved: Array<{ id: string; position: Point }>): void {
    for (const { id, position } of moved) {
      const p = { x: position.x, y: position.y };
      dragged.set(id, p);
      positions.value.set(id, p);
    }
    if (mode.value === "manual") writeStored(storageKey(), dragged);
  }

  return {
    mode,
    positions,
    vertical,
    computing,
    prepare,
    apply,
    compute,
    restore,
    setMode,
    relayout,
    placeAdded,
    recordDrag,
  };
}
