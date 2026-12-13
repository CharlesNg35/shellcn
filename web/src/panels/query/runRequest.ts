import type { EditorMark } from "@/codemirror";
import type { QueryFrame, TextRange } from "./queryResults";

// "tx" ends the open transaction (COMMIT / ROLLBACK) without replacing the
// results on screen.
export type RunMode = "run" | "all" | "explain" | "analyze" | "tx";

export interface RunRequest {
  query: string;
  cursor?: number;
  explain?: "plan" | "analyze";
  // Offset of query inside the editor text, so ranges the server reports
  // map back onto the editor.
  base: number;
}

// buildRunRequest picks what a run sends: the selection when there is one,
// else (with a statement-aware stream) the whole text and the cursor, else
// the whole text. "Run all" ignores the cursor but honours a selection.
export function buildRunRequest(
  text: string,
  selection: { from: number; to: number } | null,
  mode: RunMode,
  runAtCursor: boolean,
): RunRequest {
  const req: RunRequest = { query: text, base: 0 };
  if (selection && selection.to > selection.from) {
    req.query = text.slice(selection.from, selection.to);
    req.base = selection.from;
  } else if (mode !== "all" && runAtCursor && selection) {
    req.cursor = selection.from;
  }
  if (mode === "explain") req.explain = "plan";
  if (mode === "analyze") req.explain = "analyze";
  return req;
}

function shift(range: TextRange, base: number): TextRange {
  return { ...range, from: range.from + base, to: range.to + base };
}

// frameMarks highlights what a run touched: the executed statements, the
// failed statement and the exact spot of the error when the driver gave one.
export function frameMarks(frame: QueryFrame, base: number): EditorMark[] {
  const marks: EditorMark[] = [];
  const executed = (frame.statements ?? [])
    .map((s) => s.range)
    .filter((r): r is TextRange => Boolean(r));
  if (frame.range && !executed.length) executed.push(frame.range);
  for (const range of executed) {
    const r = shift(range, base);
    // The line mark carries the rail that finds the statement; the text mark
    // only tints it.
    marks.push({ ...r, kind: "executed", line: true });
    marks.push({ ...r, kind: "executed" });
  }
  const message = frame.error;
  if (frame.errorRange) {
    marks.push({ ...shift(frame.errorRange, base), kind: "error", message });
  } else if (frame.statementRange) {
    const r = shift(frame.statementRange, base);
    marks.push({ from: r.from, to: r.from, kind: "error", line: true });
    if (message) marks.push({ ...r, kind: "error", message });
  }
  return marks;
}

// ranText is the part of the editor text a run executed, for history.
export function ranText(
  text: string,
  frame: QueryFrame,
  request: RunRequest,
): string {
  const ranges = [
    ...(frame.statements ?? []).map((s) => s.range),
    frame.statementRange,
  ].filter((r): r is TextRange => Boolean(r));
  if (!ranges.length || request.cursor === undefined) return request.query;
  const from = Math.min(...ranges.map((r) => r.from)) + request.base;
  const to = Math.max(...ranges.map((r) => r.to)) + request.base;
  return text.slice(from, to);
}
