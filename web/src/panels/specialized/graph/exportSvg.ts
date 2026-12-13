import { Position, getSmoothStepPath } from "@xyflow/vue";
import {
  HEADER_H,
  MAX_NODE_FIELDS,
  ROW_H,
  edgeColor,
  fieldKeys,
  nodeLabel,
  nodeSize,
} from "./model";
import type { GraphEdge, GraphNode, Point, Size } from "./types";

const PADDING = 32;
const SANS =
  "Inter, ui-sans-serif, system-ui, -apple-system, 'Segoe UI', Roboto, sans-serif";
const MONO = "ui-monospace, SFMono-Regular, Menlo, Consolas, monospace";

interface Palette {
  background: string;
  card: string;
  border: string;
  header: string;
  rule: string;
  text: string;
  muted: string;
  pk: string;
  fk: string;
}

const LIGHT: Palette = {
  background: "#ffffff",
  card: "#ffffff",
  border: "#cbd5e1",
  header: "#f8fafc",
  rule: "#e2e8f0",
  text: "#0f172a",
  muted: "#64748b",
  pk: "#d97706",
  fk: "#6366f1",
};

const DARK: Palette = {
  background: "#0b1120",
  card: "#0f172a",
  border: "#334155",
  header: "#1e293b",
  rule: "#1e293b",
  text: "#f1f5f9",
  muted: "#94a3b8",
  pk: "#fbbf24",
  fk: "#818cf8",
};

export interface GraphSvgInput {
  nodes: GraphNode[];
  edges: GraphEdge[];
  positions: Map<string, Point>;
  hidden: ReadonlySet<string>;
  vertical: boolean;
  dark: boolean;
}

export interface GraphSvg {
  svg: string;
  width: number;
  height: number;
  background: string;
}

// XML 1.0 forbids C0 control characters other than tab, LF and CR, so a
// table name holding one would make the whole export unparseable.
// eslint-disable-next-line no-control-regex
const XML_INVALID = /[\u0000-\u0008\u000B\u000C\u000E-\u001F\uFFFE\uFFFF]/g;

function esc(text: string): string {
  return text
    .replace(XML_INVALID, "\uFFFD")
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;")
    .replace(/'/g, "&#39;");
}

function clip(text: string, max: number): string {
  return text.length > max ? `${text.slice(0, max - 1)}…` : text;
}

interface Anchor {
  x: number;
  y: number;
  position: Position;
}

function fieldIndex(node: GraphNode, field?: string): number {
  if (!field || !node.fields) return -1;
  const index = node.fields.findIndex((f) => f.name === field);
  return index < MAX_NODE_FIELDS ? index : -1;
}

// Mirrors the handles the canvas renders: field rows anchor on their own row,
// records otherwise on their vertical middle, plain nodes on the layout axis.
function anchor(
  node: GraphNode,
  at: Point,
  size: Size,
  side: "source" | "target",
  field: string | undefined,
  vertical: boolean,
): Anchor {
  const out = side === "source";
  const fielded = Boolean(node.fields?.length);
  const row = fieldIndex(node, field);
  if (fielded) {
    const y =
      row >= 0
        ? at.y + HEADER_H + row * ROW_H + ROW_H / 2
        : at.y + size.height / 2;
    return {
      x: out ? at.x + size.width : at.x,
      y,
      position: out ? Position.Right : Position.Left,
    };
  }
  if (vertical) {
    return {
      x: at.x + size.width / 2,
      y: out ? at.y + size.height : at.y,
      position: out ? Position.Bottom : Position.Top,
    };
  }
  return {
    x: out ? at.x + size.width : at.x,
    y: at.y + size.height / 2,
    position: out ? Position.Right : Position.Left,
  };
}

function recordCard(node: GraphNode, size: Size, p: Palette): string {
  const fields = node.fields ?? [];
  const shown = fields.slice(0, MAX_NODE_FIELDS);
  const parts = [
    `<rect width="${size.width}" height="${size.height}" rx="8" fill="${p.card}" stroke="${p.border}"/>`,
    `<path d="M0.5 8 a7.5 7.5 0 0 1 7.5 -7.5 h${size.width - 16} a7.5 7.5 0 0 1 7.5 7.5 v${HEADER_H - 8.5} h-${size.width - 1} z" fill="${p.header}"/>`,
    `<line x1="0" y1="${HEADER_H}" x2="${size.width}" y2="${HEADER_H}" stroke="${p.rule}"/>`,
    `<text x="12" y="21" font-family="${SANS}" font-size="13" font-weight="600" fill="${p.text}">${esc(clip(nodeLabel(node), 30))}</text>`,
  ];
  shown.forEach((field, i) => {
    const top = HEADER_H + i * ROW_H;
    const base = top + 15;
    const { pk, fk } = fieldKeys(field);
    if (i > 0) {
      parts.push(
        `<line x1="0" y1="${top}" x2="${size.width}" y2="${top}" stroke="${p.rule}" stroke-opacity="0.6"/>`,
      );
    }
    if (pk) {
      parts.push(
        `<circle cx="15" cy="${top + ROW_H / 2}" r="3.5" fill="${p.pk}"><title>primary key</title></circle>`,
      );
    } else if (fk) {
      parts.push(
        `<circle cx="15" cy="${top + ROW_H / 2}" r="3" fill="none" stroke="${p.fk}" stroke-width="1.5"><title>foreign key</title></circle>`,
      );
    }
    parts.push(
      `<text x="26" y="${base}" font-family="${SANS}" font-size="12" font-weight="${pk || fk ? 600 : 400}" fill="${p.text}">${esc(clip(field.name, 22))}</text>`,
    );
    if (field.type) {
      parts.push(
        `<text x="${size.width - 10}" y="${base}" text-anchor="end" font-family="${MONO}" font-size="11" fill="${p.muted}">${esc(clip(field.type, 16))}</text>`,
      );
    }
  });
  const more = fields.length - shown.length;
  if (more > 0) {
    parts.push(
      `<text x="12" y="${HEADER_H + shown.length * ROW_H + 15}" font-family="${SANS}" font-size="11" fill="${p.muted}">+${more} more</text>`,
    );
  }
  return parts.join("");
}

function plainCard(node: GraphNode, size: Size, p: Palette): string {
  return [
    `<rect width="${size.width}" height="${size.height}" rx="6" fill="${p.card}" stroke="${p.border}"/>`,
    `<text x="${size.width / 2}" y="${size.height / 2 + 4}" text-anchor="middle" font-family="${SANS}" font-size="12" fill="${p.text}">${esc(clip(nodeLabel(node), 24))}</text>`,
  ].join("");
}

function markerId(color: string): string {
  return `arrow-${color.replace(/[^a-z0-9]/gi, "")}`;
}

// Builds the whole graph as one standalone SVG from the model rather than the
// DOM, so the cost stays linear in nodes and nothing has to be mounted.
export function buildGraphSvg(input: GraphSvgInput): GraphSvg {
  const palette = input.dark ? DARK : LIGHT;
  const sizes = new Map<string, Size>();
  const byId = new Map<string, GraphNode>();
  let minX = Infinity;
  let minY = Infinity;
  let maxX = -Infinity;
  let maxY = -Infinity;
  for (const node of input.nodes) {
    const at = input.positions.get(node.id);
    if (!at) continue;
    const size = nodeSize(node);
    sizes.set(node.id, size);
    byId.set(node.id, node);
    minX = Math.min(minX, at.x);
    minY = Math.min(minY, at.y);
    maxX = Math.max(maxX, at.x + size.width);
    maxY = Math.max(maxY, at.y + size.height);
  }
  if (!byId.size) {
    minX = minY = 0;
    maxX = maxY = 0;
  }
  const width = Math.ceil(maxX - minX + PADDING * 2);
  const height = Math.ceil(maxY - minY + PADDING * 2);
  const shiftX = PADDING - minX;
  const shiftY = PADDING - minY;

  const colors = new Set<string>();
  const edgeParts: string[] = [];
  for (const edge of input.edges) {
    if (input.hidden.has(edge.label ?? "")) continue;
    const source = byId.get(edge.source);
    const target = byId.get(edge.target);
    if (!source || !target) continue;
    const from = anchor(
      source,
      input.positions.get(source.id)!,
      sizes.get(source.id)!,
      "source",
      edge.sourceField,
      input.vertical,
    );
    const to = anchor(
      target,
      input.positions.get(target.id)!,
      sizes.get(target.id)!,
      "target",
      edge.targetField,
      input.vertical,
    );
    const [d] = getSmoothStepPath({
      sourceX: from.x + shiftX,
      sourceY: from.y + shiftY,
      sourcePosition: from.position,
      targetX: to.x + shiftX,
      targetY: to.y + shiftY,
      targetPosition: to.position,
    });
    const color = edgeColor(edge.label);
    colors.add(color);
    edgeParts.push(
      `<path d="${d}" fill="none" stroke="${color}" stroke-width="1.5" marker-end="url(#${markerId(color)})"/>`,
    );
  }

  const markers = [...colors]
    .map(
      (color) =>
        `<marker id="${markerId(color)}" viewBox="-10 -10 20 20" markerWidth="12.5" markerHeight="12.5" markerUnits="strokeWidth" orient="auto-start-reverse" refX="0" refY="0"><polyline points="-5,-4 0,0 -5,4 -5,-4" fill="${color}" stroke="${color}" stroke-linecap="round" stroke-linejoin="round"/></marker>`,
    )
    .join("");

  const nodeParts: string[] = [];
  for (const [id, node] of byId) {
    const at = input.positions.get(id)!;
    const size = sizes.get(id)!;
    const body = node.fields?.length
      ? recordCard(node, size, palette)
      : plainCard(node, size, palette);
    nodeParts.push(
      `<g transform="translate(${at.x + shiftX} ${at.y + shiftY})">${body}</g>`,
    );
  }

  const svg = [
    `<svg xmlns="http://www.w3.org/2000/svg" width="${width}" height="${height}" viewBox="0 0 ${width} ${height}">`,
    `<defs>${markers}</defs>`,
    `<rect width="100%" height="100%" fill="${palette.background}"/>`,
    `<g>${edgeParts.join("")}</g>`,
    `<g>${nodeParts.join("")}</g>`,
    "</svg>",
  ].join("");
  return { svg, width, height, background: palette.background };
}
