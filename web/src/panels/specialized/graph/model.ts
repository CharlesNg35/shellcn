import { MarkerType, Position, type Edge, type Node } from "@xyflow/vue";
import type {
  GraphEdge,
  GraphField,
  GraphNode,
  GraphPayload,
  Point,
  Size,
} from "./types";

export const HEADER_H = 32;
export const ROW_H = 22;
export const RECORD_BORDER = 1;
export const NODE_ANCHOR = 7;
export const FIELD_ANCHOR = 6;
const FIELDS_WIDTH = 240;
const PLAIN_WIDTH = 170;
const PLAIN_HEIGHT = 42;
// Edge labels are drawn as DOM text; past this many edges they only add noise
// and the filter chips name them instead.
const LABELLED_EDGE_LIMIT = 60;

// Every node and edge is a live DOM element, so the first paint shows a bounded
// slice and expansion stops at a ceiling; a wide record shows a prefix of its
// fields and counts the rest.
export const INITIAL_NODE_LIMIT = 150;
export const MAX_GRAPH_NODES = 1500;
export const MAX_NODE_FIELDS = 20;

const EDGE_PALETTE = [
  "#6366f1",
  "#10b981",
  "#f59e0b",
  "#ef4444",
  "#06b6d4",
  "#8b5cf6",
  "#ec4899",
  "#14b8a6",
];

export function edgeColor(label?: string): string {
  if (!label) return "#94a3b8";
  let hash = 0;
  for (let i = 0; i < label.length; i++) {
    hash = (hash * 31 + label.charCodeAt(i)) >>> 0;
  }
  return EDGE_PALETTE[hash % EDGE_PALETTE.length];
}

export function edgeKey(e: GraphEdge, index = 0): string {
  return e.id ?? `${e.source}->${e.target}:${e.label ?? ""}:${index}`;
}

export function nodeSize(node: GraphNode): Size {
  const fields = node.fields?.length ?? 0;
  if (fields) {
    const rows = fields > MAX_NODE_FIELDS ? MAX_NODE_FIELDS + 1 : fields;
    return { width: FIELDS_WIDTH, height: HEADER_H + rows * ROW_H };
  }
  return { width: PLAIN_WIDTH, height: PLAIN_HEIGHT };
}

export function fieldKeys(field: GraphField): { pk: boolean; fk: boolean } {
  const keys = (field.key ?? "").toLowerCase().split(/[\s,]+/);
  return { pk: keys.includes("pk"), fk: keys.includes("fk") };
}

export function nodeLabel(node: GraphNode): string {
  return node.label || node.id;
}

export interface GraphSlice {
  nodes: GraphNode[];
  edges: GraphEdge[];
  total: number;
}

// Picks the first `limit` nodes so connected neighbourhoods stay together:
// biggest components first, each walked breadth-first from its best-connected
// node; unlinked nodes come last in their original order.
export function sliceGraph(payload: GraphPayload, limit: number): GraphSlice {
  const all = payload.nodes ?? [];
  const edges = payload.edges ?? [];
  if (all.length <= limit) {
    const ids = new Set(all.map((n) => n.id));
    return {
      nodes: all,
      edges: edges.filter((e) => ids.has(e.source) && ids.has(e.target)),
      total: all.length,
    };
  }
  const adj = new Map<string, string[]>();
  for (const n of all) adj.set(n.id, []);
  for (const e of edges) {
    if (e.source === e.target) continue;
    if (!adj.has(e.source) || !adj.has(e.target)) continue;
    adj.get(e.source)!.push(e.target);
    adj.get(e.target)!.push(e.source);
  }
  const degree = (id: string) => adj.get(id)!.length;
  const seen = new Set<string>();
  const comps: string[][] = [];
  for (const n of all) {
    if (seen.has(n.id)) continue;
    const comp: string[] = [];
    const queue = [n.id];
    seen.add(n.id);
    for (let i = 0; i < queue.length; i++) {
      comp.push(queue[i]);
      for (const next of adj.get(queue[i])!) {
        if (!seen.has(next)) {
          seen.add(next);
          queue.push(next);
        }
      }
    }
    comps.push(comp);
  }
  comps.sort((a, b) => b.length - a.length);

  const picked: string[] = [];
  const taken = new Set<string>();
  for (const comp of comps) {
    if (picked.length >= limit) break;
    let root = comp[0];
    for (const id of comp) if (degree(id) > degree(root)) root = id;
    const queue = [root];
    taken.add(root);
    for (let i = 0; i < queue.length && picked.length < limit; i++) {
      picked.push(queue[i]);
      const next = [...adj.get(queue[i])!].sort(
        (a, b) => degree(b) - degree(a),
      );
      for (const id of next) {
        if (!taken.has(id)) {
          taken.add(id);
          queue.push(id);
        }
      }
    }
  }
  const keep = new Set(picked);
  return {
    nodes: all.filter((n) => keep.has(n.id)),
    edges: edges.filter((e) => keep.has(e.source) && keep.has(e.target)),
    total: all.length,
  };
}

export function mergeGraph(
  base: GraphPayload,
  incoming: GraphPayload,
  maxNodes: number = MAX_GRAPH_NODES,
): { nodes: GraphNode[]; edges: GraphEdge[]; truncated: boolean } {
  const nodes = [...(base.nodes ?? [])];
  const nodeIds = new Set(nodes.map((n) => n.id));
  let truncated = false;
  for (const node of incoming.nodes ?? []) {
    if (nodeIds.has(node.id)) continue;
    if (nodes.length >= maxNodes) {
      truncated = true;
      break;
    }
    nodes.push(node);
    nodeIds.add(node.id);
  }
  const edges = [...(base.edges ?? [])];
  const keyOf = (e: GraphEdge) =>
    e.id ?? `${e.source}->${e.target}:${e.label ?? ""}`;
  const edgeKeys = new Set(edges.map(keyOf));
  for (const edge of incoming.edges ?? []) {
    const key = keyOf(edge);
    if (edgeKeys.has(key)) continue;
    if (!(nodeIds.has(edge.source) && nodeIds.has(edge.target))) continue;
    edges.push(edge);
    edgeKeys.add(key);
  }
  return { nodes, edges, truncated };
}

export type RecordNodeData = {
  label: string;
  group?: string;
  fields: GraphField[];
  inFields: string[];
  outFields: string[];
};

// The most connected node and its direct neighbours: where a first view of a
// graph too large to fit legibly starts.
export function hubNeighbourhood(
  nodes: GraphNode[],
  edges: GraphEdge[],
): string[] {
  const ids = new Set(nodes.map((n) => n.id));
  const degree = new Map<string, number>();
  for (const e of edges) {
    if (!ids.has(e.source) || !ids.has(e.target)) continue;
    degree.set(e.source, (degree.get(e.source) ?? 0) + 1);
    degree.set(e.target, (degree.get(e.target) ?? 0) + 1);
  }
  let hub = nodes[0]?.id;
  for (const n of nodes) {
    if ((degree.get(n.id) ?? 0) > (degree.get(hub ?? "") ?? 0)) hub = n.id;
  }
  if (!hub) return [];
  const around = new Set([hub]);
  for (const e of edges) {
    if (e.source === hub && ids.has(e.target)) around.add(e.target);
    if (e.target === hub && ids.has(e.source)) around.add(e.source);
  }
  return [...around];
}

export const GRAPH_COMPACT = Symbol("graph-compact");

function renderedField(node: GraphNode | undefined, name?: string): boolean {
  if (!node?.fields || !name) return false;
  const index = node.fields.findIndex((f) => f.name === name);
  return index >= 0 && index < MAX_NODE_FIELDS;
}

export function sourceHandleId(field: string): string {
  return `out:${field}`;
}

export function targetHandleId(field: string): string {
  return `in:${field}`;
}

interface FieldLinks {
  inFields: Map<string, Set<string>>;
  outFields: Map<string, Set<string>>;
}

function fieldLinks(
  byId: Map<string, GraphNode>,
  edges: GraphEdge[],
): FieldLinks {
  const inFields = new Map<string, Set<string>>();
  const outFields = new Map<string, Set<string>>();
  const add = (map: Map<string, Set<string>>, id: string, field: string) => {
    const set = map.get(id) ?? new Set<string>();
    set.add(field);
    map.set(id, set);
  };
  for (const e of edges) {
    if (renderedField(byId.get(e.source), e.sourceField)) {
      add(outFields, e.source, e.sourceField!);
    }
    if (renderedField(byId.get(e.target), e.targetField)) {
      add(inFields, e.target, e.targetField!);
    }
  }
  return { inFields, outFields };
}

function ariaLabel(node: GraphNode, degree: number): string {
  const parts = [nodeLabel(node)];
  if (node.group) parts.push(node.group);
  if (node.fields?.length) parts.push(`${node.fields.length} fields`);
  parts.push(`${degree} ${degree === 1 ? "link" : "links"}`);
  return parts.join(", ");
}

export function fieldAnchorTop(row: number): number {
  return HEADER_H + row * ROW_H + ROW_H / 2;
}

type NodeHandle = NonNullable<Node["handles"]>[number];

// The anchors RecordNode draws, in the same order and node-relative geometry
// Vue Flow would measure. Declaring them lets visible-only rendering skip
// nodes off screen instead of mounting every new node once to measure it.
export function recordHandles(data: RecordNodeData, size: Size): NodeHandle[] {
  const left = RECORD_BORDER;
  const right = size.width - RECORD_BORDER;
  const middle = size.height / 2;
  const anchor = (
    type: "source" | "target",
    centreY: number,
    side: number,
    id: string | null = null,
  ): NodeHandle => ({
    id,
    type,
    position: type === "source" ? Position.Right : Position.Left,
    x: (type === "source" ? right : left) - side / 2,
    y: centreY - side / 2,
    width: side,
    height: side,
  });
  const rows = new Map(
    data.fields.slice(0, MAX_NODE_FIELDS).map((f, i) => [f.name, i]),
  );
  const fieldY = (name: string) =>
    RECORD_BORDER + fieldAnchorTop(rows.get(name)!);
  return [
    anchor("target", middle, NODE_ANCHOR),
    anchor("source", middle, NODE_ANCHOR),
    ...data.inFields.map((name) =>
      anchor("target", fieldY(name), FIELD_ANCHOR, targetHandleId(name)),
    ),
    ...data.outFields.map((name) =>
      anchor("source", fieldY(name), FIELD_ANCHOR, sourceHandleId(name)),
    ),
  ];
}

export function toFlowNodes(
  nodes: GraphNode[],
  edges: GraphEdge[],
  positions: Map<string, Point>,
  vertical = false,
): Node<RecordNodeData>[] {
  const byId = new Map(nodes.map((n) => [n.id, n]));
  const links = fieldLinks(byId, edges);
  const degree = new Map<string, number>();
  for (const e of edges) {
    degree.set(e.source, (degree.get(e.source) ?? 0) + 1);
    if (e.target !== e.source) {
      degree.set(e.target, (degree.get(e.target) ?? 0) + 1);
    }
  }
  return nodes.map((node) => {
    const size = nodeSize(node);
    const fielded = Boolean(node.fields?.length);
    const box = fielded
      ? { width: size.width, height: size.height + 2 * RECORD_BORDER }
      : size;
    const data: RecordNodeData = {
      label: nodeLabel(node),
      group: node.group,
      fields: node.fields ?? [],
      inFields: [...(links.inFields.get(node.id) ?? [])],
      outFields: [...(links.outFields.get(node.id) ?? [])],
    };
    return {
      id: node.id,
      type: fielded ? "record" : "default",
      position: positions.get(node.id) ?? { x: 0, y: 0 },
      data,
      ariaLabel: ariaLabel(node, degree.get(node.id) ?? 0),
      class: fielded ? undefined : "shellcn-graph-node",
      style: { width: `${size.width}px` },
      initialWidth: box.width,
      initialHeight: box.height,
      handles: fielded ? recordHandles(data, box) : undefined,
      sourcePosition: vertical ? Position.Bottom : Position.Right,
      targetPosition: vertical ? Position.Top : Position.Left,
      domAttributes: fielded ? undefined : { title: data.label },
    };
  });
}

export function toFlowEdges(
  nodes: GraphNode[],
  edges: GraphEdge[],
  hiddenLabels: ReadonlySet<string>,
): Edge[] {
  const byId = new Map(nodes.map((n) => [n.id, n]));
  const showLabels = edges.length <= LABELLED_EDGE_LIMIT;
  return edges.map((edge, i) => {
    const color = edgeColor(edge.label);
    const sourceHandle = renderedField(byId.get(edge.source), edge.sourceField)
      ? sourceHandleId(edge.sourceField!)
      : undefined;
    const targetHandle = renderedField(byId.get(edge.target), edge.targetField)
      ? targetHandleId(edge.targetField!)
      : undefined;
    return {
      id: edgeKey(edge, i),
      source: edge.source,
      target: edge.target,
      sourceHandle,
      targetHandle,
      label: showLabels ? edge.label : undefined,
      data: { label: edge.label },
      type: "smoothstep",
      animated: edge.animated,
      hidden: hiddenLabels.has(edge.label ?? ""),
      style: { stroke: color },
      markerEnd: { type: MarkerType.ArrowClosed, color },
    };
  });
}
