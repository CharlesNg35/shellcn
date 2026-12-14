import { shallowRef, type Ref } from "vue";
import { useRenderGate } from "@/composables/panelLifecycle";
import {
  lineBytes,
  parseLogLine,
  splitFrame,
  systemLine,
  type LogLine,
} from "./logview/logLine";

export type { LogLine } from "./logview/logLine";

export const LOG_BUFFER_BYTES = 48 * 1024 * 1024;
export const REORDER_WINDOW = 2000;

export interface LogBufferOptions {
  // Upper bound on the retained lines' approximate heap size.
  maxBytes?: number;
  onFlush?: () => void;
}

// Frames are split into lines and parsed once on arrival; the list is capped
// by line count and by size (oldest first) and published at most once per
// animation frame (never while the panel is hidden), so a burst of frames
// costs one render. Ids only grow, which lets views process just the lines
// added since their last look.
export function useLogBuffer(
  max: number,
  options: LogBufferOptions = {},
): {
  lines: Ref<LogLine[]>;
  // Lines received so far, published with `lines`. Unlike ids it never jumps
  // when late lines re-issue the tail, so it counts arrivals.
  received: Ref<number>;
  parse: (frame: string) => LogLine[];
  push: (parsed: LogLine[]) => void;
  append: (frame: string) => void;
  appendSystem: (text: string) => void;
  // Every retained line, including ones not yet published to `lines`.
  snapshot: () => readonly LogLine[];
  clear: () => void;
} {
  const maxBytes = options.maxBytes ?? LOG_BUFFER_BYTES;
  const lines = shallowRef<LogLine[]>([]);
  const received = shallowRef(0);
  let arrived = 0;
  // Trimming in slack-sized steps keeps the per-line cost O(1) amortized.
  const slack = Math.max(64, Math.floor(max / 4));
  const byteSlack = Math.floor(maxBytes / 8);
  let store: LogLine[] = [];
  let bytes = 0;
  let seq = 0;

  function trim(countLimit: number, byteLimit: number): void {
    if (store.length <= countLimit && bytes <= byteLimit) return;
    let drop = Math.max(0, store.length - max);
    let freed = 0;
    for (let i = 0; i < drop; i += 1) freed += lineBytes(store[i]);
    while (drop < store.length && bytes - freed > maxBytes) {
      freed += lineBytes(store[drop]);
      drop += 1;
    }
    store = store.slice(drop);
    bytes -= freed;
  }

  const gate = useRenderGate(() => {
    trim(max, maxBytes);
    // A fresh array each time, so consumers see a new reference.
    lines.value = store.slice();
    received.value = arrived;
    options.onFlush?.();
  });

  function parse(frame: string): LogLine[] {
    return splitFrame(frame).map((raw) => parseLogLine(0, raw));
  }

  // The newest timestamp retained; a line older than it is a late arrival.
  let newestTs = -Infinity;

  function push(parsed: LogLine[]): void {
    if (!parsed.length) return;
    arrived += parsed.length;
    let reissueFrom = Infinity;
    for (const line of parsed) {
      bytes += lineBytes(line);
      line.id = seq++;
      if (line.source && line.ts !== undefined && line.ts < newestTs) {
        reissueFrom = Math.min(reissueFrom, insertLate(line));
        continue;
      }
      if (line.ts !== undefined) newestTs = Math.max(newestTs, line.ts);
      store.push(line);
    }
    // Ids keep growing along the list, and views see new objects for the
    // shifted lines, so they know to rebuild.
    for (let i = reissueFrom; i < store.length; i += 1) {
      store[i] = { ...store[i], id: seq++ };
    }
    trim(max + slack, maxBytes + byteSlack);
    gate.schedule();
  }

  // A source that re-attaches replays lines older than ones other sources
  // already sent. Such a line goes in by time among the newest REORDER_WINDOW
  // lines (at that window's start when older still), never ahead of its own
  // source's lines, and after the notices that precede its place.
  function insertLate(line: LogLine): number {
    const floor = Math.max(0, store.length - REORDER_WINDOW);
    let i = store.length;
    while (i > floor) {
      const prev = store[i - 1];
      if (prev.source === line.source) break;
      if (prev.ts !== undefined && prev.ts <= line.ts!) break;
      i -= 1;
    }
    while (i < store.length && store[i].ts === undefined) i += 1;
    store.splice(i, 0, line);
    return i;
  }

  function append(frame: string): void {
    push(parse(frame));
  }

  function appendSystem(text: string): void {
    push([systemLine(0, text)]);
  }

  function clear(): void {
    store = [];
    bytes = 0;
    newestTs = -Infinity;
    lines.value = [];
    received.value = arrived;
  }

  return {
    lines,
    received,
    parse,
    push,
    append,
    appendSystem,
    snapshot: () => store,
    clear,
  };
}
