export interface TraceSpan {
  id: string;
  parentId?: string;
  name: string;
  service?: string;
  startTime?: string | number;
  startMs?: number;
  durationMs: number;
  status?: string;
  tags?: Record<string, unknown>;
  [field: string]: unknown;
}

export interface TracePayload {
  traceId?: string;
  spans?: TraceSpan[];
}

export type SpanLink = "child" | "root" | "orphan" | "cycle";

export interface SpanRow {
  key: string;
  span: TraceSpan;
  depth: number;
  start: number;
  duration: number;
  offset: number;
  width: number;
  childCount: number;
  link: SpanLink;
}

export interface TraceTree {
  rows: SpanRow[];
  start: number;
  end: number;
}

const MIN_BAR_PERCENT = 0.5;

export function spanStart(span: TraceSpan): number {
  if (typeof span.startMs === "number" && Number.isFinite(span.startMs)) {
    return span.startMs;
  }
  if (typeof span.startTime === "number" && Number.isFinite(span.startTime)) {
    return span.startTime;
  }
  if (typeof span.startTime === "string") {
    const parsed = Date.parse(span.startTime);
    return Number.isFinite(parsed) ? parsed : 0;
  }
  return 0;
}

export function spanDuration(span: TraceSpan): number {
  const d = Number(span.durationMs);
  return Number.isFinite(d) && d > 0 ? d : 0;
}

function bounds(starts: number[], durations: number[]): [number, number] {
  if (!starts.length) return [0, 1];
  let min = Infinity;
  let max = -Infinity;
  for (let i = 0; i < starts.length; i++) {
    if (starts[i] < min) min = starts[i];
    const end = starts[i] + durations[i];
    if (end > max) max = end;
  }
  return [min, max];
}

// Spans arrive from arbitrary tracers, so the tree must tolerate missing
// parents, self-references, parent cycles and duplicate ids: every span is
// emitted exactly once, and anything unreachable from a true root becomes a
// root itself.
export function buildTraceTree(spans: readonly TraceSpan[]): TraceTree {
  const n = spans.length;
  const starts = new Array<number>(n);
  const durations = new Array<number>(n);
  for (let i = 0; i < n; i++) {
    starts[i] = spanStart(spans[i]);
    durations[i] = spanDuration(spans[i]);
  }
  const [start, end] = bounds(starts, durations);
  const total = Math.max(end - start, 1);

  const indexById = new Map<string, number>();
  for (let i = 0; i < n; i++) {
    const id = String(spans[i].id ?? "");
    if (!indexById.has(id)) indexById.set(id, i);
  }

  const children = new Map<number, number[]>();
  const link = new Array<SpanLink>(n);
  const roots: number[] = [];
  for (let i = 0; i < n; i++) {
    const raw = spans[i].parentId;
    const parentId = raw == null || raw === "" ? "" : String(raw);
    const parent = parentId ? indexById.get(parentId) : undefined;
    if (!parentId) {
      link[i] = "root";
      roots.push(i);
    } else if (parent === undefined) {
      link[i] = "orphan";
      roots.push(i);
    } else if (parent === i) {
      link[i] = "cycle";
      roots.push(i);
    } else {
      link[i] = "child";
      const group = children.get(parent);
      if (group) group.push(i);
      else children.set(parent, [i]);
    }
  }

  const byStart = (a: number, b: number) => starts[a] - starts[b] || a - b;
  for (const group of children.values()) group.sort(byStart);
  roots.sort(byStart);

  const rows: SpanRow[] = [];
  const visited = new Uint8Array(n);
  const stack: Array<[number, number]> = [];

  const walk = (rootIndex: number): void => {
    stack.push([rootIndex, 0]);
    while (stack.length) {
      const [i, depth] = stack.pop()!;
      if (visited[i]) continue;
      visited[i] = 1;
      const kids = children.get(i) ?? [];
      const span = spans[i];
      rows.push({
        key: String(i),
        span,
        depth,
        start: starts[i],
        duration: durations[i],
        offset: ((starts[i] - start) / total) * 100,
        width: Math.max((durations[i] / total) * 100, MIN_BAR_PERCENT),
        childCount: 0,
        link: link[i],
      });
      for (let k = kids.length - 1; k >= 0; k--) {
        if (!visited[kids[k]]) stack.push([kids[k], depth + 1]);
      }
    }
  };

  for (const r of roots) walk(r);
  if (rows.length < n) {
    const leftovers: number[] = [];
    for (let i = 0; i < n; i++) if (!visited[i]) leftovers.push(i);
    leftovers.sort(byStart);
    for (const i of leftovers) {
      if (visited[i]) continue;
      link[i] = "cycle";
      walk(i);
    }
  }

  fillChildCounts(rows);
  return { rows, start, end };
}

function fillChildCounts(rows: SpanRow[]): void {
  const open: number[] = [];
  for (let r = 0; r < rows.length; r++) {
    const depth = rows[r].depth;
    while (open.length && rows[open[open.length - 1]].depth >= depth) {
      open.pop();
    }
    if (open.length && rows[open[open.length - 1]].depth === depth - 1) {
      rows[open[open.length - 1]].childCount++;
    }
    open.push(r);
  }
}

export function visibleTreeRows(
  rows: readonly SpanRow[],
  collapsed: ReadonlySet<string>,
): SpanRow[] {
  if (!collapsed.size) return rows as SpanRow[];
  const out: SpanRow[] = [];
  let hideDeeperThan = Infinity;
  for (const row of rows) {
    if (row.depth > hideDeeperThan) continue;
    hideDeeperThan = Infinity;
    out.push(row);
    if (row.childCount && collapsed.has(row.key)) hideDeeperThan = row.depth;
  }
  return out;
}

export function filterRows(
  rows: readonly SpanRow[],
  query: string,
  service: (row: SpanRow) => string,
): SpanRow[] {
  const q = query.trim().toLowerCase();
  if (!q) return rows as SpanRow[];
  return rows.filter((row) =>
    [row.span.name, service(row), row.span.status].some((value) =>
      String(value ?? "")
        .toLowerCase()
        .includes(q),
    ),
  );
}

const SERVICE_PALETTE = [
  "#6366f1",
  "#10b981",
  "#f59e0b",
  "#06b6d4",
  "#8b5cf6",
  "#ec4899",
  "#14b8a6",
  "#84cc16",
];

export function serviceColor(service: string): string {
  let hash = 0;
  for (let i = 0; i < service.length; i++) {
    hash = (hash * 31 + service.charCodeAt(i)) >>> 0;
  }
  return SERVICE_PALETTE[hash % SERVICE_PALETTE.length];
}

export function isErrorSpan(span: TraceSpan): boolean {
  const status = String(span.status ?? "").toLowerCase();
  return status === "error" || status === "failed" || status === "fail";
}
