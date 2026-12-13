import { computed, ref, type Ref } from "vue";
import { useElementSize, useEventListener } from "@vueuse/core";

// Assumed viewport height before the element has been laid out.
const UNMEASURED = 720;

export interface FixedRow {
  index: number;
  start: number;
}

// Windowing for rows of one known height: the visible range is arithmetic on
// the scroll offset, so its cost does not grow with the number of rows (a
// measuring virtualizer walks every row whenever the list changes).
export function useFixedRows(
  scrollEl: Ref<HTMLElement | null>,
  count: () => number,
  rowHeight: number,
  overscan = 12,
) {
  const scrollTop = ref(0);
  const { height } = useElementSize(scrollEl);
  useEventListener(
    scrollEl,
    "scroll",
    () => {
      scrollTop.value = scrollEl.value?.scrollTop ?? 0;
    },
    { passive: true },
  );

  const rows = computed<FixedRow[]>(() => {
    const n = count();
    if (!n) return [];
    const first = Math.max(
      0,
      Math.floor(scrollTop.value / rowHeight) - overscan,
    );
    const last = Math.min(
      n - 1,
      Math.ceil((scrollTop.value + (height.value || UNMEASURED)) / rowHeight) +
        overscan,
    );
    const out: FixedRow[] = [];
    for (let i = first; i <= last; i += 1) {
      out.push({ index: i, start: i * rowHeight });
    }
    return out;
  });
  const totalSize = computed(() => count() * rowHeight);

  // Content growth moves the bottom without a scroll event.
  function sync(): void {
    scrollTop.value = scrollEl.value?.scrollTop ?? 0;
  }

  return { rows, totalSize, sync };
}
