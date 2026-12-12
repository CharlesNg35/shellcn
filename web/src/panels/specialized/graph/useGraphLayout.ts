import { ref, shallowRef, type Ref } from "vue";
import { layoutGraph, placeNear } from "./layout";
import { nodeSize, type GraphSlice } from "./model";
import type { GraphLayoutMode, Point, Size } from "./types";

const STORAGE_PREFIX = "shellcn:graph-positions:";

function readStored(key: string): Map<string, Point> {
  try {
    const raw = localStorage.getItem(STORAGE_PREFIX + key);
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
      localStorage.removeItem(STORAGE_PREFIX + key);
      return;
    }
    const doc: Record<string, [number, number]> = {};
    for (const [id, p] of positions)
      doc[id] = [Math.round(p.x), Math.round(p.y)];
    localStorage.setItem(STORAGE_PREFIX + key, JSON.stringify(doc));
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
  let dragged = new Map<string, Point>();

  function compute(): void {
    const { nodes, edges } = slice.value;
    const next = layoutGraph(
      nodes.map((n) => ({ id: n.id, size: nodeSize(n) })),
      edges,
      mode.value,
      aspect(),
    );
    for (const [id, p] of dragged) if (next.has(id)) next.set(id, { ...p });
    positions.value = next;
  }

  function restore(): void {
    dragged = mode.value === "manual" ? readStored(storageKey()) : new Map();
  }

  function setMode(next: GraphLayoutMode): void {
    if (next === mode.value) return;
    mode.value = next;
    dragged = next === "manual" ? readStored(storageKey()) : new Map();
    compute();
  }

  function relayout(): void {
    dragged = new Map();
    if (mode.value === "manual") writeStored(storageKey(), dragged);
    compute();
  }

  function placeAdded(anchorId: string, ids: string[]): void {
    if (!ids.length) return;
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
    compute,
    restore,
    setMode,
    relayout,
    placeAdded,
    recordDrag,
  };
}
