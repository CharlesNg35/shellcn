export function escapeRegExp(text: string): string {
  return text.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
}

export type Highlighted<T extends { text: string }> = T & { match?: boolean };

// Start and end offsets of each match in a text.
export type MatchRange = [number, number];

// Finds what a text matches; offsets are into the text as given.
export type TextMatcher = (text: string) => MatchRange[];

const MAX_RANGES = 500;

// Every non-empty match of a global pattern, capped so a huge text stays cheap.
export function regexRanges(text: string, pattern: RegExp): MatchRange[] {
  const ranges: MatchRange[] = [];
  pattern.lastIndex = 0;
  for (const match of text.matchAll(pattern)) {
    const start = match.index ?? 0;
    const end = start + match[0].length;
    if (end > start) ranges.push([start, end]);
    if (ranges.length > MAX_RANGES) break;
  }
  return ranges;
}

// Splits text segments at the given ranges of their joined text so a view can
// mark them; a range may span segments. The segments keep their own fields
// (styles), so styled text stays styled.
export function markRanges<T extends { text: string }>(
  segments: T[],
  ranges: readonly MatchRange[],
): Highlighted<T>[] {
  if (!ranges.length) return segments;
  const full = segments.map((s) => s.text).join("");
  const out: Highlighted<T>[] = [];
  let offset = 0;
  let r = 0;
  for (const segment of segments) {
    const segStart = offset;
    const segEnd = offset + segment.text.length;
    let cursor = segStart;
    while (r < ranges.length && ranges[r]![0] < segEnd) {
      const [mStart, mEnd] = ranges[r]!;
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

// Splits text segments at every match of a global pattern; zero-length
// matches are skipped.
export function highlight<T extends { text: string }>(
  segments: T[],
  pattern: RegExp | null,
): Highlighted<T>[] {
  if (!pattern) return segments;
  return markRanges(
    segments,
    regexRanges(segments.map((s) => s.text).join(""), pattern),
  );
}

// foldChar is a character's caseless form beyond JavaScript's simple folding,
// as databases compare case-insensitively: ß and ẞ fold to "ss", İ to "i".
function foldChar(ch: string): string {
  if (ch === "İ") return "i";
  const lower = ch.toLowerCase();
  return lower.includes("ß") ? lower.replace(/ß/g, "ss") : lower;
}

// foldCase is text in its caseless form, for building a pattern from a search
// term the way foldedMatcher reads the text it searches.
export function foldCase(text: string): string {
  let out = "";
  for (const ch of text) out += foldChar(ch);
  return out;
}

// foldedMatcher matches a pattern built from foldCase'd terms against the
// caseless form of a text, then maps each range back onto the original
// characters, so a mark covers whole characters even where one folds to two
// ("ß" to "ss") or two-unit characters fold to one.
export function foldedMatcher(pattern: RegExp): TextMatcher {
  return (text) => {
    let folded = "";
    const from: number[] = [];
    const to: number[] = [];
    let i = 0;
    for (const ch of text) {
      const f = foldChar(ch);
      for (let k = 0; k < f.length; k++) {
        from.push(i);
        to.push(i + ch.length);
      }
      folded += f;
      i += ch.length;
    }
    const out: MatchRange[] = [];
    for (const [start, end] of regexRanges(folded, pattern)) {
      const range: MatchRange = [from[start]!, to[end - 1]!];
      const last = out[out.length - 1];
      if (last && range[0] < last[1]) last[1] = Math.max(last[1], range[1]);
      else out.push(range);
    }
    return out;
  };
}
