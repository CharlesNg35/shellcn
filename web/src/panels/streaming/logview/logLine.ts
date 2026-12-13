import { hasAnsi, stripAnsi } from "./ansi";
import { detectLevel, type LogLevel } from "./logLevel";

// Longer lines are cut for display; the whole text stays available to copy,
// filter and download.
export const LINE_DISPLAY_MAX = 16 * 1024;

export interface LogLine {
  // Stable identity (a row's key) from arrival on.
  id: number;
  // Position in the list, ascending; it differs from `id` only after a late
  // line was merged in ahead of it.
  seq?: number;
  // The message as shown: no source prefix, timestamp or escape sequences, and
  // at most LINE_DISPLAY_MAX characters.
  text: string;
  // The message with its escape sequences, kept only when it has any.
  body?: string;
  // The whole message when `text` was cut for display.
  full?: string;
  ansi: boolean;
  source?: string;
  ts?: number;
  tsText?: string;
  level?: LogLevel;
  // A notice from the viewer itself, never parsed as a log line.
  system?: boolean;
  // A system line the server sent about the stream ("No pods found").
  notice?: boolean;
}

// Starts a notice line from the server; it mirrors the SDK's LogNoticeMark.
const NOTICE_MARK = "\u001e";

const SOURCE = /^\[([^\]\s][^\]]{0,252})\] /;
const TIMESTAMP =
  /^(\d{4}-\d{2}-\d{2}[T ]\d{2}:\d{2}:\d{2}(?:[.,]\d{1,9})?(?:Z|[+-]\d{2}:?\d{2})) ?/;

function parseTimestamp(value: string): number | undefined {
  const ms = Date.parse(value.replace(",", ".").replace(" ", "T"));
  return Number.isNaN(ms) ? undefined : ms;
}

// A frame is a batch of whole lines, each ending in a newline.
export function splitFrame(frame: string): string[] {
  const lines = frame.split("\n");
  if (lines.length > 1 && lines[lines.length - 1] === "") lines.pop();
  for (let i = 0; i < lines.length; i += 1) {
    if (lines[i].endsWith("\r")) lines[i] = lines[i].slice(0, -1);
  }
  return lines;
}

function displayCut(text: string): string {
  let end = LINE_DISPLAY_MAX;
  const code = text.charCodeAt(end - 1);
  if (code >= 0xd800 && code <= 0xdbff) end -= 1;
  return text.slice(0, end);
}

export function parseLogLine(id: number, raw: string): LogLine {
  if (raw.startsWith(NOTICE_MARK)) {
    return { ...systemLine(id, stripAnsi(raw.slice(1))), notice: true };
  }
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
  const escaped = hasAnsi(rest);
  const plain = escaped ? stripAnsi(rest) : rest;
  const line: LogLine = { id, text: plain, ansi: false };
  if (plain.length > LINE_DISPLAY_MAX) {
    line.text = displayCut(plain);
    line.full = plain;
  } else if (escaped) {
    line.ansi = true;
    line.body = rest;
  }
  if (source) line.source = source;
  if (ts !== undefined) {
    line.ts = ts;
    line.tsText = tsText;
  }
  const level = detectLevel(line.text);
  if (level) line.level = level;
  return line;
}

export function lineOrder(line: LogLine): number {
  return line.seq ?? line.id;
}

export function systemLine(id: number, text: string): LogLine {
  return { id, text, ansi: false, system: true };
}

// The whole message, whether or not it was cut for display.
export function fullText(line: LogLine): string {
  return line.full ?? line.text;
}

// Approximate heap cost of a line (UTF-16 strings plus object overhead).
export function lineBytes(line: LogLine): number {
  return (
    96 +
    2 *
      (line.text.length +
        (line.body?.length ?? 0) +
        (line.full?.length ?? 0) +
        (line.tsText?.length ?? 0) +
        (line.source?.length ?? 0))
  );
}

// The text a line exports as: what the viewer shows, without escape codes.
export function exportText(line: LogLine, timestamps: boolean): string {
  const parts: string[] = [];
  if (line.source) parts.push(`[${line.source}]`);
  if (timestamps && line.tsText) parts.push(line.tsText);
  parts.push(fullText(line));
  return parts.join(" ");
}
