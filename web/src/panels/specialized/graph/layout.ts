import dagre from "@dagrejs/dagre";
import type { GraphLayoutMode, Point, Size } from "./types";

export interface LayoutNode {
  id: string;
  size: Size;
}

export interface LayoutEdge {
  source: string;
  target: string;
}

interface Block {
  width: number;
  height: number;
  positions: Map<string, Point>;
}

const NODE_GAP = 36;
const RANK_GAP = 90;
const BLOCK_GAP = 80;
const CELL_GAP = 24;
// Hubs with at least this many single-link neighbours get those neighbours
// tiled under them; a layered layout would otherwise stack them in one rank.
const FOLD_MIN_LEAVES = 4;
export const DEFAULT_ASPECT = 1.6;

function adjacency(
  ids: Set<string>,
  edges: LayoutEdge[],
): Map<string, Set<string>> {
  const adj = new Map<string, Set<string>>();
  for (const id of ids) adj.set(id, new Set());
  for (const e of edges) {
    if (e.source === e.target) continue;
    if (!ids.has(e.source) || !ids.has(e.target)) continue;
    adj.get(e.source)!.add(e.target);
    adj.get(e.target)!.add(e.source);
  }
  return adj;
}

export function connectedComponents(
  order: string[],
  adj: Map<string, Set<string>>,
): string[][] {
  const seen = new Set<string>();
  const out: string[][] = [];
  for (const start of order) {
    if (seen.has(start)) continue;
    const comp: string[] = [];
    const queue = [start];
    seen.add(start);
    for (let i = 0; i < queue.length; i++) {
      const id = queue[i];
      comp.push(id);
      for (const next of adj.get(id) ?? []) {
        if (seen.has(next)) continue;
        seen.add(next);
        queue.push(next);
      }
    }
    out.push(comp);
  }
  return out;
}

function gridBlock(
  ids: string[],
  sizes: Map<string, Size>,
  aspect = DEFAULT_ASPECT,
): Block {
  const positions = new Map<string, Point>();
  if (!ids.length) return { width: 0, height: 0, positions };
  let cellW = 0;
  let sumH = 0;
  for (const id of ids) {
    const s = sizes.get(id)!;
    cellW = Math.max(cellW, s.width);
    sumH += s.height;
  }
  const avgH = sumH / ids.length;
  const cols = Math.max(
    1,
    Math.min(
      ids.length,
      Math.ceil(
        Math.sqrt(
          (aspect * ids.length * (avgH + CELL_GAP)) / (cellW + CELL_GAP),
        ),
      ),
    ),
  );
  let y = 0;
  let width = 0;
  for (let row = 0; row * cols < ids.length; row++) {
    let rowH = 0;
    for (let col = 0; col < cols; col++) {
      const id = ids[row * cols + col];
      if (id === undefined) break;
      const x = col * (cellW + CELL_GAP);
      positions.set(id, { x, y });
      const s = sizes.get(id)!;
      rowH = Math.max(rowH, s.height);
      width = Math.max(width, x + s.width);
    }
    y += rowH + CELL_GAP;
  }
  return { width, height: y - CELL_GAP, positions };
}

function foldLeaves(
  comp: string[],
  adj: Map<string, Set<string>>,
): Map<string, string[]> {
  const byHub = new Map<string, string[]>();
  for (const id of comp) {
    const links = adj.get(id)!;
    if (links.size !== 1) continue;
    const hub = links.values().next().value as string;
    if (adj.get(hub)!.size === 1) continue;
    const list = byHub.get(hub) ?? [];
    list.push(id);
    byHub.set(hub, list);
  }
  for (const [hub, leaves] of byHub) {
    if (leaves.length < FOLD_MIN_LEAVES) byHub.delete(hub);
  }
  return byHub;
}

// Leaves pointing at the hub sit in a block before it, leaves it points at in a
// block after it, so every folded edge runs in the layout direction.
interface Fold {
  before: Block;
  after: Block;
  size: Size;
}

const SIDE_ASPECT = 0.5;

function fold(
  hub: string,
  leaves: string[],
  edges: LayoutEdge[],
  sizes: Map<string, Size>,
): Fold {
  const leafSet = new Set(leaves);
  const incoming = new Set<string>();
  for (const e of edges) {
    if (e.target === hub && leafSet.has(e.source)) incoming.add(e.source);
  }
  const before = gridBlock(
    leaves.filter((l) => incoming.has(l)),
    sizes,
    SIDE_ASPECT,
  );
  const after = gridBlock(
    leaves.filter((l) => !incoming.has(l)),
    sizes,
    SIDE_ASPECT,
  );
  const own = sizes.get(hub)!;
  const gap = (b: Block) => (b.positions.size ? b.width + RANK_GAP : 0);
  return {
    before,
    after,
    size: {
      width: gap(before) + own.width + gap(after),
      height: Math.max(own.height, before.height, after.height),
    },
  };
}

function layered(
  comp: string[],
  edges: LayoutEdge[],
  adj: Map<string, Set<string>>,
  sizes: Map<string, Size>,
  rankdir: "LR" | "TB",
  folding: boolean,
): Block {
  const folded = folding ? foldLeaves(comp, adj) : new Map<string, string[]>();
  const leafOf = new Set<string>();
  const hubs = new Map<string, Fold>();
  for (const [hub, leaves] of folded) {
    for (const leaf of leaves) leafOf.add(leaf);
    hubs.set(hub, fold(hub, leaves, edges, sizes));
  }

  const g = new dagre.graphlib.Graph();
  g.setDefaultEdgeLabel(() => ({}));
  g.setGraph({ rankdir, nodesep: NODE_GAP, ranksep: RANK_GAP });
  const members = new Set(comp);
  for (const id of comp) {
    if (leafOf.has(id)) continue;
    const { width, height } = hubs.get(id)?.size ?? sizes.get(id)!;
    g.setNode(id, { width, height });
  }
  for (const e of edges) {
    if (e.source === e.target) continue;
    if (!members.has(e.source) || !members.has(e.target)) continue;
    if (leafOf.has(e.source) || leafOf.has(e.target)) continue;
    g.setEdge(e.source, e.target);
  }
  dagre.layout(g);

  const positions = new Map<string, Point>();
  const place = (block: Block, x: number, y: number) => {
    for (const [leaf, p] of block.positions) {
      positions.set(leaf, { x: x + p.x, y: y + p.y });
    }
  };
  for (const id of g.nodes()) {
    const placed = g.node(id);
    const hub = hubs.get(id);
    const box = hub?.size ?? sizes.get(id)!;
    const left = placed.x - box.width / 2;
    const top = placed.y - box.height / 2;
    if (!hub) {
      positions.set(id, { x: left, y: top });
      continue;
    }
    const own = sizes.get(id)!;
    const hubX = hub.before.positions.size
      ? left + hub.before.width + RANK_GAP
      : left;
    positions.set(id, { x: hubX, y: top + (box.height - own.height) / 2 });
    place(hub.before, left, top + (box.height - hub.before.height) / 2);
    place(
      hub.after,
      hubX + own.width + RANK_GAP,
      top + (box.height - hub.after.height) / 2,
    );
  }
  return normalize(positions, sizes);
}

function normalize(
  positions: Map<string, Point>,
  sizes: Map<string, Size>,
): Block {
  let minX = Infinity;
  let minY = Infinity;
  let maxX = -Infinity;
  let maxY = -Infinity;
  for (const [id, p] of positions) {
    const s = sizes.get(id)!;
    minX = Math.min(minX, p.x);
    minY = Math.min(minY, p.y);
    maxX = Math.max(maxX, p.x + s.width);
    maxY = Math.max(maxY, p.y + s.height);
  }
  if (!positions.size) return { width: 0, height: 0, positions };
  for (const p of positions.values()) {
    p.x -= minX;
    p.y -= minY;
  }
  return { width: maxX - minX, height: maxY - minY, positions };
}

function shelfPack(blocks: Block[], aspect: number): Map<string, Point> {
  const out = new Map<string, Point>();
  let area = 0;
  let widest = 0;
  for (const b of blocks) {
    area += (b.width + BLOCK_GAP) * (b.height + BLOCK_GAP);
    widest = Math.max(widest, b.width);
  }
  const rowWidth = Math.max(widest, Math.sqrt(area * aspect));
  let x = 0;
  let y = 0;
  let rowH = 0;
  for (const b of blocks) {
    if (x > 0 && x + b.width > rowWidth) {
      x = 0;
      y += rowH + BLOCK_GAP;
      rowH = 0;
    }
    for (const [id, p] of b.positions) out.set(id, { x: x + p.x, y: y + p.y });
    x += b.width + BLOCK_GAP;
    rowH = Math.max(rowH, b.height);
  }
  return out;
}

function stack(blocks: Block[], direction: "LR" | "TB"): Map<string, Point> {
  const out = new Map<string, Point>();
  let offset = 0;
  for (const b of blocks) {
    if (!b.positions.size) continue;
    for (const [id, p] of b.positions) {
      out.set(
        id,
        direction === "LR"
          ? { x: p.x, y: offset + p.y }
          : { x: offset + p.x, y: p.y },
      );
    }
    offset += (direction === "LR" ? b.height : b.width) + BLOCK_GAP;
  }
  return out;
}

export function layoutGraph(
  nodes: LayoutNode[],
  edges: LayoutEdge[],
  mode: GraphLayoutMode = "grid",
  aspect = DEFAULT_ASPECT,
): Map<string, Point> {
  const sizes = new Map<string, Size>();
  const order: string[] = [];
  for (const n of nodes) {
    if (sizes.has(n.id)) continue;
    sizes.set(n.id, n.size);
    order.push(n.id);
  }
  const adj = adjacency(new Set(order), edges);
  const comps = connectedComponents(order, adj);
  const isolated = comps.filter((c) => c.length === 1).map((c) => c[0]);
  const linked = comps.filter((c) => c.length > 1);

  if (mode === "lr" || mode === "tb") {
    const rankdir = mode === "lr" ? "LR" : "TB";
    const main = layered(linked.flat(), edges, adj, sizes, rankdir, false);
    return stack([main, gridBlock(isolated, sizes)], rankdir);
  }

  const blocks = linked
    .map((c) => layered(c, edges, adj, sizes, "LR", true))
    .sort((a, b) => b.height - a.height || b.width - a.width);
  if (isolated.length) blocks.push(gridBlock(isolated, sizes, aspect));
  return shelfPack(blocks, aspect);
}

// Places nodes added after the first layout next to the node they came from,
// leaving every existing position untouched.
export function placeNear(
  anchor: Point & Size,
  ids: string[],
  sizes: Map<string, Size>,
): Map<string, Point> {
  const block = gridBlock(ids, sizes);
  const out = new Map<string, Point>();
  const x = anchor.x + anchor.width + RANK_GAP;
  for (const [id, p] of block.positions) {
    out.set(id, { x: x + p.x, y: anchor.y + p.y });
  }
  return out;
}
