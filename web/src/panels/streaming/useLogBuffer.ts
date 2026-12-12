import { shallowRef, type Ref } from "vue";
import { useRenderGate } from "@/composables/panelLifecycle";
import { parseLogLine, splitFrame, type LogLine } from "./logview/logLine";

export type { LogLine } from "./logview/logLine";

// Frames are split into lines and parsed once on arrival; the capped list is
// published at most once per animation frame (never while the panel is
// hidden), so a burst of frames costs one render. Ids only grow, which lets
// views process just the lines added since their last look.
export function useLogBuffer(
  max: number,
  onFlush?: () => void,
): {
  lines: Ref<LogLine[]>;
  append: (frame: string) => void;
  clear: () => void;
} {
  const lines = shallowRef<LogLine[]>([]);
  // Trimming in slack-sized steps keeps the per-line cost O(1) amortized.
  const slack = Math.max(64, Math.floor(max / 4));
  let store: LogLine[] = [];
  let seq = 0;

  const gate = useRenderGate(() => {
    if (store.length > max) store = store.slice(store.length - max);
    // A fresh array each time, so consumers see a new reference.
    lines.value = store.slice();
    onFlush?.();
  });

  function append(frame: string): void {
    for (const raw of splitFrame(frame)) {
      store.push(parseLogLine(seq++, raw));
    }
    if (store.length > max + slack) store = store.slice(store.length - max);
    gate.schedule();
  }

  function clear(): void {
    store = [];
    lines.value = [];
  }

  return { lines, append, clear };
}
