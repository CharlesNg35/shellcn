export function escapeRegExp(text: string): string {
  return text.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
}

export type Highlighted<T extends { text: string }> = T & { match?: boolean };

// Splits text segments at every match of a global pattern so a view can mark
// them; a match may span segments, and zero-length matches are skipped. The
// segments keep their own fields (styles), so styled text stays styled.
export function highlight<T extends { text: string }>(
  segments: T[],
  pattern: RegExp | null,
): Highlighted<T>[] {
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
