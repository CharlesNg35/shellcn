import { shallowRef, type Ref } from "vue";
import { RingBuffer } from "@/lib/ringBuffer";
import { useRenderGate } from "@/composables/panelLifecycle";

export interface LogLine {
  id: number;
  text: string;
  search: string;
}

// Lines land in a bounded ring and are published at most once per animation
// frame, so a burst of thousands of frames costs one render; nothing is
// rendered while the panel is hidden. Lines carry a stable id so rolling the cap
// patches the two ends of the list instead of rediffing every row.
export function useLogBuffer(
  max: number,
  onFlush?: () => void,
): {
  lines: Ref<LogLine[]>;
  append: (text: string) => void;
  clear: () => void;
} {
  const lines = shallowRef<LogLine[]>([]);
  const ring = new RingBuffer<LogLine>(max);
  let seq = 0;

  // A fresh array each time: PrimeVue's VirtualScroller only recomputes its
  // scroll extent when it sees a new items reference.
  const gate = useRenderGate(() => {
    lines.value = ring.toArray();
    onFlush?.();
  });

  function append(text: string): void {
    ring.push({ id: seq++, text, search: text.toLowerCase() });
    gate.schedule();
  }

  function clear(): void {
    ring.clear();
    lines.value = [];
  }

  return { lines, append, clear };
}
