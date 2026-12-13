import type { AnsiSegment } from "./ansi";
import type { LogLevel } from "./logLevel";
import { fullText, type LogLine } from "./logLine";

export interface LogQuery {
  text: string;
  regex: boolean;
  caseSensitive: boolean;
  levels: readonly LogLevel[];
  // Only lines from these sources; empty means every source.
  sources?: readonly string[];
}

export interface LogMatcher {
  // True when the query narrows the lines at all.
  active: boolean;
  error: string | null;
  test: (line: LogLine) => boolean;
  // Global pattern for highlighting matches, absent without a text query.
  pattern: RegExp | null;
}

function escapeRegExp(text: string): string {
  return text.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
}

export function buildMatcher(query: LogQuery): LogMatcher {
  const needle = query.regex ? query.text : query.text.trim();
  const levels = new Set(query.levels);
  const levelFilter = levels.size > 0;
  const sources = new Set(query.sources ?? []);
  const sourceFilter = sources.size > 0;
  let pattern: RegExp | null = null;
  let error: string | null = null;
  if (needle) {
    try {
      pattern = new RegExp(
        query.regex ? needle : escapeRegExp(needle),
        query.caseSensitive ? "g" : "gi",
      );
    } catch (err) {
      error = err instanceof Error ? err.message : "Invalid pattern";
    }
  }
  const textTest = (line: LogLine): boolean => {
    if (!needle) return true;
    if (error || !pattern) return false;
    pattern.lastIndex = 0;
    return pattern.test(fullText(line));
  };
  return {
    active: Boolean(needle) || levelFilter || sourceFilter,
    error,
    pattern: error ? null : pattern,
    // Viewer notices mark gaps in the stream, so they stay in every view.
    test: (line) =>
      line.system === true ||
      ((!levelFilter || (line.level !== undefined && levels.has(line.level))) &&
        (!sourceFilter ||
          (line.source !== undefined && sources.has(line.source))) &&
        textTest(line)),
  };
}

export interface HighlightedSegment extends AnsiSegment {
  match?: boolean;
}

// Splits styled segments at every match so the row can mark them; a match may
// span segments, and zero-length matches are skipped.
export function highlight(
  segments: AnsiSegment[],
  pattern: RegExp | null,
): HighlightedSegment[] {
  if (!pattern) return segments;
  const full = segments.map((s) => s.text).join("");
  const ranges: [number, number][] = [];
  pattern.lastIndex = 0;
  for (const match of full.matchAll(pattern)) {
    const start = match.index ?? 0;
    const end = start + match[0].length;
    if (end > start) ranges.push([start, end]);
    if (ranges.length > 500) break;
  }
  if (!ranges.length) return segments;
  const out: HighlightedSegment[] = [];
  let offset = 0;
  let r = 0;
  for (const segment of segments) {
    const segStart = offset;
    const segEnd = offset + segment.text.length;
    let cursor = segStart;
    while (r < ranges.length && ranges[r][0] < segEnd) {
      const [mStart, mEnd] = ranges[r];
      const from = Math.max(mStart, segStart);
      const to = Math.min(mEnd, segEnd);
      if (from > cursor) {
        out.push({ ...segment, text: full.slice(cursor, from) });
      }
      if (to > from) {
        out.push({ ...segment, text: full.slice(from, to), match: true });
      }
      cursor = Math.max(cursor, to);
      if (mEnd <= segEnd) r += 1;
      else break;
    }
    if (cursor < segEnd)
      out.push({ ...segment, text: full.slice(cursor, segEnd) });
    offset = segEnd;
  }
  return out;
}
