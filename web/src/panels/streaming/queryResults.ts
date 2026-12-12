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
}

export interface QueryFrame extends Partial<StatementResult> {
  requestId?: string;
  error?: string;
  requiresConfirmation?: boolean;
  confirmMessage?: string;
  statementIndex?: number;
  statements?: StatementResult[];
  inTransaction?: boolean;
  transactionPrepared?: boolean;
  // Interim frame while the rest of a result past the row limit is read and
  // discarded: the rows kept so far and how many rows were read in total.
  progress?: boolean;
  rowsRead?: number;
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

export function statementResults(frame: QueryFrame): StatementResult[] {
  if (frame.statements?.length) {
    return frame.statements.map((s) => ({ ...s, rows: s.rows ?? [] }));
  }
  return [
    {
      columns: frame.columns ?? [],
      columnTypes: frame.columnTypes,
      rows: frame.rows ?? [],
      rowCount: frame.rowCount,
      elapsedMs: frame.elapsedMs,
      statement: frame.statement,
      commandTag: frame.commandTag,
      truncated: frame.truncated,
      rowLimit: frame.rowLimit,
    },
  ];
}

export function resultSummary(result: StatementResult): string {
  if (result.truncated && result.rowLimit) {
    return `first ${result.rowLimit} rows`;
  }
  if (result.commandTag) return result.commandTag;
  const count = result.rowCount ?? result.rows.length;
  return `${count} ${count === 1 ? "row" : "rows"}`;
}

// Large values are capped for the grid; the full value stays in the result
// set for copy and export.
const DISPLAY_CAP = 2000;

export function cellText(value: unknown): string {
  if (value === null || value === undefined) return "NULL";
  const text =
    typeof value === "object" ? JSON.stringify(value) : String(value);
  return text.length > DISPLAY_CAP
    ? `${text.slice(0, DISPLAY_CAP)}… (${text.length} chars)`
    : text;
}

export function cellTitle(value: unknown): string {
  if (value === null || value === undefined) return "NULL";
  if (value === "") return "Empty string";
  const text =
    typeof value === "object" ? JSON.stringify(value, null, 2) : String(value);
  return text.length > DISPLAY_CAP * 5
    ? `${text.slice(0, DISPLAY_CAP * 5)}…`
    : text;
}
