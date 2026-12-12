import { hasAnsi, stripAnsi } from "./ansi";
import { detectLevel, type LogLevel } from "./logLevel";

export interface LogLine {
  id: number;
  // The message without the source prefix, timestamp or escape sequences.
  text: string;
  // The message with its escape sequences, for colored rendering.
  body: string;
  ansi: boolean;
  source?: string;
  ts?: number;
  tsText?: string;
  level?: LogLevel;
  search: string;
}

const SOURCE = /^\[([^\]\s][^\]]{0,252})\] /;
const TIMESTAMP =
  /^(\d{4}-\d{2}-\d{2}[T ]\d{2}:\d{2}:\d{2}(?:[.,]\d{1,9})?(?:Z|[+-]\d{2}:?\d{2})) ?/;

function parseTimestamp(value: string): number | undefined {
  const ms = Date.parse(value.replace(",", ".").replace(" ", "T"));
  return Number.isNaN(ms) ? undefined : ms;
}

// A frame is a batch of whole lines. Older producers send one line per frame
// without a trailing newline; `\r\n` endings are normalized.
export function splitFrame(frame: string): string[] {
  const lines = frame.split("\n");
  if (lines.length > 1 && lines[lines.length - 1] === "") lines.pop();
  for (let i = 0; i < lines.length; i += 1) {
    if (lines[i].endsWith("\r")) lines[i] = lines[i].slice(0, -1);
  }
  return lines;
}

export function parseLogLine(id: number, raw: string): LogLine {
  let rest = raw;
  let source: string | undefined;
  const src = SOURCE.exec(rest);
  if (src) {
    source = src[1];
    rest = rest.slice(src[0].length);
  }
  let ts: number | undefined;
  let tsText: string | undefined;
  const stamp = TIMESTAMP.exec(rest);
  if (stamp) {
    ts = parseTimestamp(stamp[1]);
    if (ts !== undefined) {
      tsText = stamp[1];
      rest = rest.slice(stamp[0].length);
    }
  }
  const ansi = hasAnsi(rest);
  const text = ansi ? stripAnsi(rest) : rest;
  const line: LogLine = {
    id,
    text,
    body: rest,
    ansi,
    search: text.toLowerCase(),
  };
  if (source) line.source = source;
  if (ts !== undefined) {
    line.ts = ts;
    line.tsText = tsText;
  }
  const level = detectLevel(text);
  if (level) line.level = level;
  return line;
}

// The text a line exports as: what the viewer shows, without escape codes.
export function exportText(line: LogLine, timestamps: boolean): string {
  const parts: string[] = [];
  if (line.source) parts.push(`[${line.source}]`);
  if (timestamps && line.tsText) parts.push(line.tsText);
  parts.push(line.text);
  return parts.join(" ");
}
