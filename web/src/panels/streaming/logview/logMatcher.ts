import { escapeRegExp, highlight, type Highlighted } from "@/lib/textMatch";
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

export type HighlightedSegment = Highlighted<AnsiSegment>;

export { highlight };
