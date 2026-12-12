import type { LogLine } from "./logLine";

// How far back the boundary is reconstructed; one source rarely logs more
// lines than this under a single timestamp.
const LOOKBACK = 5000;

const UTC = /^(\d{4}-\d{2}-\d{2})[T ](\d{2}:\d{2}:\d{2})(?:[.,](\d{1,9}))?Z$/;

// A key that sorts like the instant it names, at nanosecond precision when the
// runtime gave one.
export function timeKey(tsText: string, ts: number): string {
  const m = UTC.exec(tsText);
  if (m) return `${m[1]}T${m[2]}.${(m[3] ?? "").padEnd(9, "0")}`;
  const iso = new Date(ts).toISOString();
  return `${iso.slice(0, 19)}.${iso.slice(20, 23)}000000`;
}

interface Cursor {
  key: string;
  tsText: string;
  // Lines already shown at exactly `key`, by text, with their count.
  seen: Map<string, number>;
}

export interface ResumePoint {
  // The `since` to resume from: the oldest last-shown time of any source.
  since: string;
  // False for a replayed line the viewer already shows.
  accept: (line: LogLine) => boolean;
}

// Runtimes resume inclusively (docker's `since`) or at whole seconds (the
// kubelet's sinceTime), so a resumed stream replays lines the viewer already
// has. Per source, everything older than its last shown line and the lines
// already shown at that exact time are dropped; the first newer line ends the
// filtering for that source.
export function resumePoint(lines: readonly LogLine[]): ResumePoint | null {
  const cursors = new Map<string, Cursor>();
  const settled = new Set<string>();
  const floor = Math.max(0, lines.length - LOOKBACK);
  for (let i = lines.length - 1; i >= floor; i -= 1) {
    const line = lines[i];
    if (line.system || line.tsText === undefined || line.ts === undefined) {
      continue;
    }
    const source = line.source ?? "";
    if (settled.has(source)) continue;
    const key = timeKey(line.tsText, line.ts);
    const cursor = cursors.get(source);
    if (!cursor) {
      cursors.set(source, {
        key,
        tsText: line.tsText,
        seen: new Map([[line.text, 1]]),
      });
    } else if (key === cursor.key) {
      cursor.seen.set(line.text, (cursor.seen.get(line.text) ?? 0) + 1);
    } else {
      settled.add(source);
    }
  }
  if (!cursors.size) return null;

  let oldest: Cursor | undefined;
  for (const cursor of cursors.values()) {
    if (!oldest || cursor.key < oldest.key) oldest = cursor;
  }

  return {
    since: oldest!.tsText,
    accept(line) {
      if (line.system || line.tsText === undefined || line.ts === undefined) {
        return true;
      }
      const source = line.source ?? "";
      const cursor = cursors.get(source);
      if (!cursor) return true;
      const key = timeKey(line.tsText, line.ts);
      if (key < cursor.key) return false;
      if (key === cursor.key) {
        const count = cursor.seen.get(line.text) ?? 0;
        if (count === 0) return true;
        if (count === 1) cursor.seen.delete(line.text);
        else cursor.seen.set(line.text, count - 1);
        return false;
      }
      cursors.delete(source);
      return true;
    },
  };
}
