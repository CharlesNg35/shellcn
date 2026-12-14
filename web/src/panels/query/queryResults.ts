import { cellJson, decodeJsonCells, isJsonDataType } from "@/lib/jsonCell";

export interface TextRange {
  from: number;
  to: number;
  line?: boolean;
}

export interface PlanColumn {
  key: string;
  label: string;
  numeric?: boolean;
}

export interface PlanNode {
  title: string;
  detail?: string[];
  values?: Record<string, unknown>;
  children?: PlanNode[];
}

export interface QueryPlan {
  analyze?: boolean;
  columns: PlanColumn[];
  nodes: PlanNode[];
  summary?: { label: string; value: string }[];
  raw?: string;
}

export interface StatementResult {
  columns: string[];
  columnTypes?: string[];
  rows: unknown[][];
  rowCount?: number;
  elapsedMs?: number;
  statement?: string;
  commandTag?: string;
  truncated?: boolean;
  rowLimit?: number;
  range?: TextRange;
  // Names the server-side cursor holding the rows past the limit, while more
  // can be fetched.
  cursor?: string;
  // A failure the statement ran despite, e.g. the rest of an earlier paged
  // read failing before a COMMIT.
  warning?: string;
}

// What the stream's session allows, sent once when it opens.
export interface QueryStreamInfo {
  readOnly: boolean;
  transactions: boolean;
  rowLimit?: number;
}

export interface QueryFrame extends Partial<StatementResult> {
  info?: QueryStreamInfo;
  requestId?: string;
  error?: string;
  requiresConfirmation?: boolean;
  confirmMessage?: string;
  statementIndex?: number;
  statementRange?: TextRange;
  errorRange?: TextRange;
  statements?: StatementResult[];
  plan?: QueryPlan;
  inTransaction?: boolean;
  transactionPrepared?: boolean;
  notice?: string;
  // Interim frame while the rest of a result past the row limit is read and
  // discarded: the rows kept so far and how many rows were read in total.
  progress?: boolean;
  rowsRead?: number;
  // Answers a fetch-more request for this cursor; statements[0] is the page.
  fetchMore?: string;
}

export function newRequestId(): string {
  return globalThis.crypto?.randomUUID?.() ?? `${Date.now()}-${Math.random()}`;
}

// A frame answers the pending request when it echoes its id. Streams that do
// not echo ids answer in order, so an id-less frame is accepted as well.
export function answersRequest(
  frame: QueryFrame,
  pending: string | null,
): boolean {
  return !frame.requestId || frame.requestId === pending;
}

// appendPage adds a fetched page to the result whose cursor it was read from.
export function appendPage(
  results: StatementResult[],
  cursor: string,
  page: StatementResult,
): StatementResult[] {
  return results.map((r) => {
    if (r.cursor !== cursor) return r;
    const rows = r.rows.concat(page.rows ?? []);
    return {
      ...r,
      rows,
      rowCount: rows.length,
      truncated: page.truncated,
      cursor: page.cursor,
    };
  });
}

// dropCursor marks a result's remaining rows as no longer fetchable.
export function dropCursor(
  results: StatementResult[],
  cursor: string,
): StatementResult[] {
  return results.map((r) =>
    r.cursor === cursor ? { ...r, cursor: undefined } : r,
  );
}

export function statementResults(frame: QueryFrame): StatementResult[] {
  if (frame.statements?.length) {
    return frame.statements.map((s) =>
      withJsonCells({ ...s, rows: s.rows ?? [] }),
    );
  }
  return [
    withJsonCells({
      columns: frame.columns ?? [],
      columnTypes: frame.columnTypes,
      rows: frame.rows ?? [],
      rowCount: frame.rowCount,
      elapsedMs: frame.elapsedMs,
      statement: frame.statement,
      commandTag: frame.commandTag,
      truncated: frame.truncated,
      rowLimit: frame.rowLimit,
      range: frame.range,
    }),
  ];
}

function withJsonCells(result: StatementResult): StatementResult {
  const docs = (result.columnTypes ?? []).flatMap((t, i) =>
    isJsonDataType(t) ? [i] : [],
  );
  if (docs.length) {
    for (const row of result.rows) decodeJsonCells(row, docs);
  }
  return result;
}

const WRITE_TAG =
  /^(insert|update|delete|replace|merge|create|drop|alter|rename)\b/i;

export function resultSummary(result: StatementResult): string {
  if (result.truncated && result.rowLimit) {
    const shown = Math.max(result.rows.length, result.rowLimit);
    return `first ${shown.toLocaleString()} rows`;
  }
  const tag = result.commandTag?.trim();
  // A write that also returns rows (RETURNING, a Mongo write's reply) is
  // summarised by what it changed.
  if (tag && (result.columns.length === 0 || WRITE_TAG.test(tag))) {
    return affectedSummary(tag);
  }
  const count = result.rowCount ?? result.rows.length;
  return `${count.toLocaleString()} ${count === 1 ? "row" : "rows"}`;
}

// A DML tag such as "UPDATE 3" or "INSERT 0 2" reads as the rows it changed.
function affectedSummary(tag: string): string {
  const match = /^(INSERT|UPDATE|DELETE|MERGE|REPLACE|COPY)\b.*?(\d+)$/i.exec(
    tag.trim(),
  );
  if (!match) return tag;
  const count = Number(match[2]);
  const verb = match[1].toUpperCase();
  const past: Record<string, string> = {
    INSERT: "inserted",
    UPDATE: "updated",
    DELETE: "deleted",
    MERGE: "merged",
    REPLACE: "replaced",
    COPY: "copied",
  };
  return `${count.toLocaleString()} ${count === 1 ? "row" : "rows"} ${past[verb]}`;
}

export function elapsedLabel(ms: number | undefined): string {
  if (ms == null) return "";
  if (ms < 1000) return `${ms} ms`;
  return `${(ms / 1000).toFixed(ms < 10_000 ? 2 : 1)} s`;
}

// Large values are capped for the grid; the full value stays in the result
// set for copy and export.
const DISPLAY_CAP = 2000;

export function cellText(value: unknown): string {
  if (value === null || value === undefined) return "NULL";
  const text = typeof value === "object" ? cellJson(value) : String(value);
  return text.length > DISPLAY_CAP
    ? `${text.slice(0, DISPLAY_CAP)}… (${text.length} chars)`
    : text;
}

export function cellTitle(value: unknown): string {
  if (value === null || value === undefined) return "NULL";
  if (value === "") return "Empty string";
  const text = typeof value === "object" ? cellJson(value, 2) : String(value);
  return text.length > DISPLAY_CAP * 5
    ? `${text.slice(0, DISPLAY_CAP * 5)}…`
    : text;
}
